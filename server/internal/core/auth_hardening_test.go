package core_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/pocketbase/pocketbase/apis"
	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tests"
	"github.com/pocketbase/pocketbase/tools/hook"
	"github.com/pocketbase/pocketbase/tools/security"

	hubcore "github.com/raultrujillo27/home-hub/server/internal/core"
	"github.com/raultrujillo27/home-hub/server/internal/core/coretest"
)

// trustForwardedFor lets each scenario pick its client IP via X-Forwarded-For.
func trustForwardedFor(t testing.TB, app *tests.TestApp, _ *core.ServeEvent) {
	app.Settings().TrustedProxy.Headers = []string{"X-Forwarded-For"}
}

func attempt(t *testing.T, factory func(testing.TB) *tests.TestApp, otpID, code, ip string, status int) {
	t.Helper()
	s := tests.ApiScenario{
		Name: fmt.Sprintf("%s/%s from %s", otpID, code, ip), Method: http.MethodPost, URL: authOTPURL,
		Body:    coretest.Body(t, map[string]any{"otpId": otpID, "password": code}),
		Headers: map[string]string{"X-Forwarded-For": ip}, ExpectedStatus: status,
		NotExpectedContent: []string{`"token"`}, TestAppFactory: factory, DisableTestAppCleanup: true,
	}
	if status == 200 {
		s.NotExpectedContent, s.ExpectedContent = nil, []string{`"token":"`}
	}
	s.Test(t)
}

func seed(t *testing.T, factory func(testing.TB) *tests.TestApp, otpIDs ...string) {
	t.Helper()
	app := factory(t)
	trustForwardedFor(t, app, nil)
	for _, id := range otpIDs {
		seedOTP(id, false)(t, app, nil)
	}
}

func TestOTPBruteForceAcrossIPs(t *testing.T) {
	w := coretest.NewWorld(t, nil)

	t.Run("per code", func(t *testing.T) {
		factory := sharedApp(t, w)
		seed(t, factory, "otpbrute0000000")
		for i := 1; i <= 5; i++ {
			attempt(t, factory, "otpbrute0000000", "000000", fmt.Sprintf("10.0.0.%d", i), 400)
		}
		attempt(t, factory, "otpbrute0000000", "123456", "10.0.0.9", 400)
	})

	t.Run("per user across codes", func(t *testing.T) {
		factory := sharedApp(t, w)
		seed(t, factory, "otpusera0000000", "otpuserb0000000", "otpuserc0000000")
		ip := 0
		for id, fails := range map[string]int{"otpusera0000000": 4, "otpuserb0000000": 4, "otpuserc0000000": 2} {
			for range fails {
				ip++
				attempt(t, factory, id, "000000", fmt.Sprintf("10.0.1.%d", ip), 400)
			}
		}
		attempt(t, factory, "otpuserc0000000", "123456", "10.0.1.99", 400)
	})

	t.Run("control: a few failures do not burn the code", func(t *testing.T) {
		factory := sharedApp(t, w)
		seed(t, factory, "otpcontrol00000")
		attempt(t, factory, "otpcontrol00000", "000000", "10.0.2.1", 400)
		attempt(t, factory, "otpcontrol00000", "123456", "10.0.2.2", 200)
	})
}

// The 6th failure from one IP must look the same (429) for a real and a fake otpId.
func TestAuthWithOTPLimitSameForRealAndFake(t *testing.T) {
	w := coretest.NewWorld(t, nil)
	for name, seedIt := range map[string]bool{"otpreal00000000": true, "otpfake00000000": false} {
		t.Run(name, func(t *testing.T) {
			factory := sharedApp(t, w)
			if seedIt {
				seedOTP(name, false)(t, factory(t), nil)
			}
			for i := 1; i <= 6; i++ {
				status := 400
				if i == 6 {
					status = 429
				}
				attempt(t, factory, name, "000000", "", status)
			}
		})
	}
}

func TestRequestOTPCap(t *testing.T) {
	w := coretest.NewWorld(t, nil)
	factory := sharedApp(t, w)
	app := factory(t)
	app.Settings().RateLimits.Enabled = false
	ids := map[string]bool{}
	for i := 1; i <= 11; i++ {
		s := tests.ApiScenario{
			Name: fmt.Sprintf("request %d", i), Method: http.MethodPost, URL: requestOTPURL,
			Body:           coretest.Body(t, map[string]any{"email": aliceEmail}),
			ExpectedStatus: 200, ExpectedContent: []string{`"otpId":`},
			TestAppFactory: factory, DisableTestAppCleanup: true,
			AfterTestFunc: func(t testing.TB, _ *tests.TestApp, res *http.Response) {
				ids[readBody(t, res)] = true
			},
		}
		if i == 11 {
			s.Delay = mailDelay
		}
		s.Test(t)
	}
	if len(ids) != 11 {
		t.Errorf("distinct otpIds = %d, want 11 (a repeated id reveals the account)", len(ids))
	}
	if n, err := app.CountRecords(core.CollectionNameOTPs); err != nil || n != 3 {
		t.Errorf("otps = %d (%v), want 3", n, err)
	}
	// Rotation: requests 1-6 each send a fresh, valid code (the oldest is
	// dropped beyond 3 live); 7-11 hit the per-user email cap.
	if n := app.TestMailer.TotalSend(); n != 6 {
		t.Fatalf("emails = %d, want 6", n)
	}
	otps, err := app.FindAllOTPsByRecord(mustAlice(t, app))
	if err != nil {
		t.Fatal(err)
	}
	// Each live OTP must match a code that was emailed (the 3 newest ones).
	valid := 0
	for _, msg := range app.TestMailer.Messages() {
		code := regexp.MustCompile(`\b\d{6}\b`).FindString(msg.HTML)
		for _, o := range otps {
			if o.ValidatePassword(code) {
				valid++
			}
		}
	}
	if valid != 3 {
		t.Errorf("emailed codes still valid = %d, want 3", valid)
	}
}

func TestSettingsSaveDoesNotPersistSMTPSecret(t *testing.T) {
	var token string
	w := coretest.NewWorld(t, func(app core.App) error {
		su, err := hubcoreSuperuser(app)
		if err != nil {
			return err
		}
		token, err = su.NewAuthToken()
		return err
	})
	// Generated at runtime so no credential-like literal lives in the repo.
	smtpPass := "fixture-" + security.RandomString(16)
	env := map[string]string{
		"SMTP_HOST": "smtp.example.test", "SMTP_USER": "smtp-user-x", "SMTP_PASSWORD": smtpPass,
		"SMTP_SENDER": "hub@example.test",
	}
	s := tests.ApiScenario{
		Name: "dashboard settings save", Method: http.MethodPatch, URL: "/api/settings",
		Body:    coretest.Body(t, map[string]any{"meta": map[string]any{"appName": "Otro nombre"}}),
		Headers: map[string]string{"Authorization": token}, ExpectedStatus: 200, ExpectedContent: []string{`"appName":"Otro nombre"`},
		TestAppFactory: func(t testing.TB) *tests.TestApp {
			app := w.App(t)
			hubcore.ConfigureFromEnv(app, func(k string) string { return env[k] })
			return app
		},
		AfterTestFunc: func(t testing.TB, app *tests.TestApp, _ *http.Response) {
			var raw string
			if err := app.DB().NewQuery("SELECT value FROM _params WHERE id = 'settings'").Row(&raw); err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(raw, "Otro nombre") {
				t.Fatalf("settings row not readable: %q", raw)
			}
			for _, secret := range []string{smtpPass, "smtp-user-x", "smtp.example.test"} {
				if strings.Contains(raw, secret) {
					t.Errorf("_params persists env SMTP value %q", secret)
				}
			}
			if smtp := app.Settings().SMTP; !smtp.Enabled || smtp.Password != smtpPass {
				t.Errorf("env SMTP must stay applied in memory: enabled=%v", smtp.Enabled)
			}
		},
	}
	s.Test(t)
}

func hubcoreSuperuser(app core.App) (*core.Record, error) {
	c, err := app.FindCollectionByNameOrId(core.CollectionNameSuperusers)
	if err != nil {
		return nil, err
	}
	su := core.NewRecord(c)
	su.SetEmail("root@example.test")
	su.SetPassword("root-password-123")
	return su, app.Save(su)
}

func mustAlice(t testing.TB, app core.App) *core.Record {
	t.Helper()
	u, err := app.FindRecordById("users", coretest.Alice)
	if err != nil {
		t.Fatal(err)
	}
	return u
}

// A concurrent burst from rotating IPs must not get more than 5 codes checked.
func TestOTPBruteForceConcurrent(t *testing.T) {
	w := coretest.NewWorld(t, nil)
	app := w.App(t)
	defer app.Cleanup()
	seed(t, func(testing.TB) *tests.TestApp { return app }, "otpburst0000000")

	var checked atomic.Int32 // requests that reach PocketBase with the OTP still present
	router, err := apis.NewRouter(app)
	if err != nil {
		t.Fatal(err)
	}
	var mux http.Handler
	err = app.OnServe().Trigger(&core.ServeEvent{App: app, Router: router}, func(se *core.ServeEvent) error {
		se.Router.Bind(&hook.Handler[*core.RequestEvent]{Priority: 100, Func: func(e *core.RequestEvent) error {
			if _, err := e.App.FindOTPById("otpburst0000000"); err == nil {
				checked.Add(1)
			}
			return e.Next()
		}})
		m, err := se.Router.BuildMux()
		mux = m
		return err
	})
	if err != nil {
		t.Fatal(err)
	}

	var wg sync.WaitGroup
	for i := range 20 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			req := httptest.NewRequest(http.MethodPost, authOTPURL, strings.NewReader(`{"otpId":"otpburst0000000","password":"000000"}`))
			req.Header.Set("content-type", "application/json")
			req.Header.Set("X-Forwarded-For", fmt.Sprintf("10.0.3.%d", i+1))
			mux.ServeHTTP(httptest.NewRecorder(), req)
		}()
	}
	wg.Wait()
	if n := checked.Load(); n > 5 {
		t.Errorf("%d attempts were checked against the code, want at most 5", n)
	}
}
