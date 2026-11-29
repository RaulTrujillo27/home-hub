package core_test

import (
	"encoding/json"
	"io"
	"net/http"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tests"

	hubcore "github.com/raultrujillo27/home-hub/server/internal/core"
	"github.com/raultrujillo27/home-hub/server/internal/core/coretest"
)

const (
	requestOTPURL = "/api/collections/users/request-otp"
	authOTPURL    = "/api/collections/users/auth-with-otp"
	aliceEmail    = coretest.Alice + "@example.test"
	adminPassword = "correct-horse-battery-1"
	mailDelay     = 150 * time.Millisecond
)

var otpBody = regexp.MustCompile(`^\{"otpId":"[a-z0-9]{15}"\}$`)

// sharedApp returns one app for several scenarios (state carries over).
func sharedApp(t *testing.T, w *coretest.World) func(testing.TB) *tests.TestApp {
	app := w.App(t)
	t.Cleanup(app.Cleanup)
	return func(testing.TB) *tests.TestApp { return app }
}

func readBody(t testing.TB, res *http.Response) string {
	t.Helper()
	b, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestPasswordLoginRejected(t *testing.T) {
	w := coretest.NewWorld(t, func(app core.App) error {
		admin, err := app.FindRecordById("users", coretest.Admin)
		if err != nil {
			return err
		}
		admin.SetPassword(adminPassword)
		return app.Save(admin)
	})
	s := tests.ApiScenario{
		Name: "admin with the right password", Method: http.MethodPost, URL: "/api/collections/users/auth-with-password",
		Body:           coretest.Body(t, map[string]any{"identity": coretest.Admin + "@example.test", "password": adminPassword}),
		ExpectedStatus: 403, ExpectedContent: []string{`"data":{}`}, NotExpectedContent: []string{`"token"`},
		TestAppFactory: w.App,
	}
	s.Test(t)
}

func TestOTPLogin(t *testing.T) {
	w := coretest.NewWorld(t, nil)
	factory := sharedApp(t, w)

	var code, otpID, token string
	request := tests.ApiScenario{
		Name: "request otp", Method: http.MethodPost, URL: requestOTPURL,
		Body:           coretest.Body(t, map[string]any{"email": aliceEmail}),
		ExpectedStatus: 200, ExpectedContent: []string{`"otpId":`},
		Delay: mailDelay, TestAppFactory: factory, DisableTestAppCleanup: true,
		AfterTestFunc: func(t testing.TB, app *tests.TestApp, res *http.Response) {
			otpID = strings.Split(readBody(t, res), `"`)[3]
			if n := app.TestMailer.TotalSend(); n != 1 {
				t.Fatalf("emails = %d, want 1", n)
			}
			msg := app.TestMailer.LastMessage()
			if msg.To[0].Address != aliceEmail {
				t.Fatalf("to = %s", msg.To[0].Address)
			}
			if !strings.Contains(msg.Subject, "código") {
				t.Errorf("subject not in Spanish: %q", msg.Subject)
			}
			if !strings.Contains(msg.HTML, "10 minutos") {
				t.Errorf("body lacks the expiry notice: %q", msg.HTML)
			}
			code = regexp.MustCompile(`\b\d{6}\b`).FindString(msg.HTML)
			if code == "" {
				t.Fatalf("no 6-digit code in body: %q", msg.HTML)
			}
		},
	}
	request.Test(t)

	login := tests.ApiScenario{
		Name: "auth with otp", Method: http.MethodPost, URL: authOTPURL,
		Body:           coretest.Body(t, map[string]any{"otpId": otpID, "password": code}),
		ExpectedStatus: 200, ExpectedContent: []string{`"token":"`, `"id":"` + coretest.Alice + `"`},
		TestAppFactory: factory, DisableTestAppCleanup: true,
		AfterTestFunc: func(t testing.TB, _ *tests.TestApp, res *http.Response) {
			var out struct{ Token string }
			if err := json.Unmarshal([]byte(readBody(t, res)), &out); err != nil {
				t.Fatal(err)
			}
			token = out.Token
		},
	}
	login.Test(t)

	refresh := tests.ApiScenario{
		Name: "auth refresh with the otp session", Method: http.MethodPost, URL: "/api/collections/users/auth-refresh",
		Headers: map[string]string{"Authorization": token}, ExpectedStatus: 200, ExpectedContent: []string{`"token":"`},
		TestAppFactory: factory, DisableTestAppCleanup: true,
	}
	refresh.Test(t)
}

func TestOTPNoEnumeration(t *testing.T) {
	w := coretest.NewWorld(t, nil)
	bodies := map[string]string{}
	for name, email := range map[string]string{"existing": aliceEmail, "unknown": "nobody@example.test"} {
		s := tests.ApiScenario{
			Name: name, Method: http.MethodPost, URL: requestOTPURL,
			Body:           coretest.Body(t, map[string]any{"email": email}),
			ExpectedStatus: 200, ExpectedContent: []string{`"otpId":`},
			Delay: mailDelay, TestAppFactory: w.App,
			AfterTestFunc: func(t testing.TB, app *tests.TestApp, res *http.Response) {
				bodies[name] = readBody(t, res)
				if name != "unknown" {
					return
				}
				if n := app.TestMailer.TotalSend(); n != 0 {
					t.Errorf("emails = %d, want 0", n)
				}
				if n, err := app.CountRecords("users"); err != nil || n != 4 {
					t.Errorf("users = %d (%v), want 4: no account must be created", n, err)
				}
				if n, err := app.CountRecords(core.CollectionNameOTPs); err != nil || n != 0 {
					t.Errorf("otps = %d (%v), want 0", n, err)
				}
			},
		}
		s.Test(t)
	}
	for name, b := range bodies {
		if !otpBody.MatchString(b) {
			t.Errorf("%s: body %q does not have the common shape", name, b)
		}
	}
}

func TestOTPRejected(t *testing.T) {
	w := coretest.NewWorld(t, nil)
	scenarios := []tests.ApiScenario{
		{Name: "wrong code", Method: http.MethodPost, URL: authOTPURL, Body: coretest.Body(t, map[string]any{"otpId": "otpwrong0000000", "password": "654321"}), BeforeTestFunc: seedOTP("otpwrong0000000", false), ExpectedStatus: 400, NotExpectedContent: []string{`"token"`}},
		{Name: "expired code", Method: http.MethodPost, URL: authOTPURL, Body: coretest.Body(t, map[string]any{"otpId": "otpexpired00000", "password": "123456"}), BeforeTestFunc: seedOTP("otpexpired00000", true), ExpectedStatus: 400, NotExpectedContent: []string{`"token"`}},
		{Name: "valid code (control)", Method: http.MethodPost, URL: authOTPURL, Body: coretest.Body(t, map[string]any{"otpId": "otpvalid0000000", "password": "123456"}), BeforeTestFunc: seedOTP("otpvalid0000000", false), ExpectedStatus: 200, ExpectedContent: []string{`"token":"`}},
	}
	for _, s := range scenarios {
		s.TestAppFactory = w.App
		s.Test(t)
	}
}

// seedOTP stores a 123456 OTP for Alice (optionally already expired).
func seedOTP(id string, expired bool) func(testing.TB, *tests.TestApp, *core.ServeEvent) {
	return func(t testing.TB, app *tests.TestApp, _ *core.ServeEvent) {
		otp := core.NewOTP(app)
		otp.Id = id
		otp.SetCollectionRef(mustCollectionID(t, app, "users"))
		otp.SetRecordRef(coretest.Alice)
		otp.SetPassword("123456")
		if err := app.Save(otp); err != nil {
			t.Fatal(err)
		}
		if expired {
			old := time.Now().Add(-11 * time.Minute).UTC().Format("2006-01-02 15:04:05.000Z")
			if _, err := app.DB().NewQuery("UPDATE _otps SET created = {:c} WHERE id = {:id}").
				Bind(map[string]any{"c": old, "id": id}).Execute(); err != nil {
				t.Fatal(err)
			}
		}
	}
}

func mustCollectionID(t testing.TB, app core.App, name string) string {
	t.Helper()
	c, err := app.FindCollectionByNameOrId(name)
	if err != nil {
		t.Fatal(err)
	}
	return c.Id
}

func TestRateLimitSpanish(t *testing.T) {
	w := coretest.NewWorld(t, nil)
	factory := sharedApp(t, w)
	for i := 1; i <= 6; i++ {
		s := tests.ApiScenario{
			Name: "request otp", Method: http.MethodPost, URL: requestOTPURL,
			Body:           coretest.Body(t, map[string]any{"email": "nobody@example.test"}),
			ExpectedStatus: 200, ExpectedContent: []string{`"otpId":`},
			TestAppFactory: factory, DisableTestAppCleanup: true,
		}
		if i == 6 {
			s.ExpectedStatus, s.ExpectedContent = 429, []string{"Demasiadas peticiones"}
		}
		s.Test(t)
	}
}

func TestSignupStillClosed(t *testing.T) {
	w := coretest.NewWorld(t, nil)
	s := tests.ApiScenario{
		Name: "anonymous create without password", Method: http.MethodPost, URL: "/api/collections/users/records",
		Body:           coretest.Body(t, map[string]any{"email": "new@example.test"}),
		ExpectedStatus: 403, ExpectedContent: []string{`"data":{}`}, TestAppFactory: w.App,
	}
	s.Test(t)
}

func TestAuthConfig(t *testing.T) {
	w := coretest.NewWorld(t, nil)
	app := w.App(t)
	defer app.Cleanup()

	users, err := app.FindCollectionByNameOrId("users")
	if err != nil {
		t.Fatal(err)
	}
	if users.PasswordAuth.Enabled {
		t.Error("password auth must be disabled")
	}
	if !users.OTP.Enabled || users.OTP.Length != 6 || users.OTP.Duration != 600 {
		t.Errorf("otp = %+v, want enabled, 6 digits, 600 s", users.OTP)
	}
	if users.MFA.Enabled {
		t.Error("mfa must be disabled")
	}
	if users.AuthToken.Duration != 30*24*3600 {
		t.Errorf("auth token duration = %d, want 30 days", users.AuthToken.Duration)
	}

	rl := app.Settings().RateLimits
	if !rl.Enabled {
		t.Fatal("rate limits must be enabled")
	}
	for _, label := range []string{"users:requestOTP", "users:authWithOTP"} {
		rule, ok := rl.FindRateLimitRule([]string{label})
		if !ok || rule.Label != label {
			t.Errorf("%s: matched %+v (%v)", label, rule, ok)
		}
	}
	// #60: anonymous hub routes are per IP for everyone; the rest of
	// /api/hub/ is per IP only for guests (signed-in users: per user).
	guest, signedIn := []string{"", "@guest"}, []string{"", "@auth"}
	for _, c := range []struct {
		path, label, audience string
		as                    []string
	}{
		{"/api/hub/join", "/api/hub/join", "", guest},
		{"/api/hub/join", "/api/hub/join", "", signedIn},
		{"/api/hub/access", "/api/hub/access", "", signedIn},
		{"/api/hub/households/x/modules", "/api/hub/", "@guest", guest},
	} {
		rule, ok := rl.FindRateLimitRule([]string{"POST " + c.path, c.path}, c.as...)
		if !ok || rule.Label != c.label || rule.Audience != c.audience || rule.MaxRequests != 30 || rule.Duration != 60 {
			t.Errorf("%s as %v: matched %+v (%v)", c.path, c.as, rule, ok)
		}
	}
	if rule, ok := rl.FindRateLimitRule([]string{"GET /api/hub/households/x/modules", "/api/hub/households/x/modules"}, signedIn...); ok && rule.Label == "/api/hub/" {
		t.Errorf("signed-in hub routes must not use the per-IP /api/hub/ rule: %+v", rule)
	}
}

func TestNewUserHasRandomPassword(t *testing.T) {
	w := coretest.NewWorld(t, nil)
	app := w.App(t)
	defer app.Cleanup()

	a, err := hubcore.NewUser(app, "  New.Person@Example.TEST ", "Nueva")
	if err != nil {
		t.Fatal(err)
	}
	b, err := hubcore.NewUser(app, "other@example.test", "")
	if err != nil {
		t.Fatal(err)
	}
	for _, u := range []*core.Record{a, b} {
		if err := app.Save(u); err != nil {
			t.Fatal(err)
		}
	}
	if a.Email() != "new.person@example.test" || a.GetString("name") != "Nueva" {
		t.Errorf("email/name = %q/%q", a.Email(), a.GetString("name"))
	}
	if a.GetString("password:hash") == "" || a.GetString("password:hash") == b.GetString("password:hash") {
		t.Error("each user needs its own random password hash")
	}
}

func TestEnsureAdmin(t *testing.T) {
	w := coretest.NewWorld(t, nil)
	role := func(t *testing.T, app core.App, email string) string {
		t.Helper()
		u, err := app.FindAuthRecordByEmail("users", email)
		if err != nil {
			t.Fatal(err)
		}
		return u.GetString("platform_role")
	}
	count := func(t *testing.T, app core.App) int64 {
		t.Helper()
		n, err := app.CountRecords("users")
		if err != nil {
			t.Fatal(err)
		}
		return n
	}

	t.Run("creates once", func(t *testing.T) {
		app := w.App(t)
		defer app.Cleanup()
		for range 2 {
			if err := hubcore.EnsureAdmin(app, " Boss@Example.test ", "Jefa"); err != nil {
				t.Fatal(err)
			}
		}
		if n := count(t, app); n != 5 {
			t.Fatalf("users = %d, want 5", n)
		}
		u, err := app.FindAuthRecordByEmail("users", "boss@example.test")
		if err != nil {
			t.Fatal(err)
		}
		if u.GetString("platform_role") != "admin" || u.GetString("name") != "Jefa" || u.GetString("password:hash") == "" {
			t.Errorf("admin = %v", u.PublicExport())
		}
	})

	t.Run("promotes existing user and keeps name", func(t *testing.T) {
		app := w.App(t)
		defer app.Cleanup()
		if err := hubcore.EnsureAdmin(app, aliceEmail, "Otro"); err != nil {
			t.Fatal(err)
		}
		if got := role(t, app, aliceEmail); got != "admin" {
			t.Errorf("role = %q", got)
		}
		u, _ := app.FindRecordById("users", coretest.Alice)
		if u.GetString("name") != coretest.Alice || count(t, app) != 4 {
			t.Error("must not rename or create users")
		}
	})

	t.Run("never demotes", func(t *testing.T) {
		app := w.App(t)
		defer app.Cleanup()
		if err := hubcore.EnsureAdmin(app, aliceEmail, ""); err != nil {
			t.Fatal(err)
		}
		if got := role(t, app, coretest.Admin+"@example.test"); got != "admin" {
			t.Errorf("existing admin role = %q", got)
		}
	})

	t.Run("no email does nothing", func(t *testing.T) {
		app := w.App(t)
		defer app.Cleanup()
		if err := hubcore.EnsureAdmin(app, "  ", "x"); err != nil {
			t.Fatal(err)
		}
		if n := count(t, app); n != 4 {
			t.Errorf("users = %d, want 4", n)
		}
	})
}

func TestApplySMTP(t *testing.T) {
	w := coretest.NewWorld(t, nil)
	env := func(m map[string]string) func(string) string { return func(k string) string { return m[k] } }

	t.Run("configured", func(t *testing.T) {
		app := w.App(t)
		defer app.Cleanup()
		err := hubcore.ApplySMTP(app, env(map[string]string{
			"SMTP_HOST": "smtp.example.test", "SMTP_PORT": "465", "SMTP_USER": "u", "SMTP_PASSWORD": "p",
			"SMTP_SENDER": "Casa <hub@example.test>", "SMTP_TLS": "true",
		}))
		if err != nil {
			t.Fatal(err)
		}
		s := app.Settings()
		if !s.SMTP.Enabled || s.SMTP.Host != "smtp.example.test" || s.SMTP.Port != 465 || s.SMTP.Username != "u" || s.SMTP.Password != "p" || !s.SMTP.TLS {
			t.Errorf("smtp = %+v", s.SMTP)
		}
		if s.Meta.SenderAddress != "hub@example.test" || s.Meta.SenderName != "Casa" {
			t.Errorf("sender = %q <%q>", s.Meta.SenderName, s.Meta.SenderAddress)
		}
	})

	t.Run("no host disables smtp", func(t *testing.T) {
		app := w.App(t)
		defer app.Cleanup()
		if err := hubcore.ApplySMTP(app, env(nil)); err != nil {
			t.Fatal(err)
		}
		if app.Settings().SMTP.Enabled {
			t.Error("smtp must be disabled")
		}
	})

	t.Run("invalid values fail", func(t *testing.T) {
		app := w.App(t)
		defer app.Cleanup()
		for _, m := range []map[string]string{
			{"SMTP_HOST": "h", "SMTP_PORT": "abc", "SMTP_SENDER": "hub@example.test"},
			{"SMTP_HOST": "h", "SMTP_SENDER": "not-an-email"},
		} {
			if err := hubcore.ApplySMTP(app, env(m)); err == nil {
				t.Errorf("%v: want error", m)
			}
		}
	})
}
