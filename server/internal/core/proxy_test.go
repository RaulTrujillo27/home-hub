package core_test

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tests"

	hubcore "github.com/raultrujillo27/home-hub/server/internal/core"
	"github.com/raultrujillo27/home-hub/server/internal/core/coretest"
)

// envMap adapts a map to the getenv signature used by the Apply* functions.
func envMap(m map[string]string) func(string) string {
	return func(k string) string { return m[k] }
}

// tailscaleProxy is the production setting (compose.yaml): Tailscale serve
// sets X-Forwarded-For to the client address.
var tailscaleProxy = envMap(map[string]string{"HUB_TRUSTED_PROXY_HEADER": "X-Forwarded-For"})

// viaProxy sends one failing OTP check with the X-Forwarded-For value the
// proxy forwards.
func viaProxy(t *testing.T, factory func(testing.TB) *tests.TestApp, otpID, xff string, status int) {
	t.Helper()
	s := tests.ApiScenario{
		Name: fmt.Sprintf("%s from %q", otpID, xff), Method: http.MethodPost, URL: authOTPURL,
		Body:    coretest.Body(t, map[string]any{"otpId": otpID, "password": "000000"}),
		Headers: map[string]string{"X-Forwarded-For": xff}, ExpectedStatus: status,
		NotExpectedContent: []string{`"token"`}, TestAppFactory: factory, DisableTestAppCleanup: true,
	}
	s.Test(t)
}

// TestTrustedProxyFromEnv covers the #14 note on #5: behind Tailscale the
// client IP is the right-most X-Forwarded-For entry (the one the proxy adds),
// so a client that forges the header is limited alone, and nobody else is.
func TestTrustedProxyFromEnv(t *testing.T) {
	w := coretest.NewWorld(t, nil)

	t.Run("right-most IP: a forged header only limits its sender", func(t *testing.T) {
		factory := sharedApp(t, w)
		app := factory(t)
		app.Settings().TrustedProxy.UseLeftmostIP = true // env must win
		if err := hubcore.ApplyTrustedProxy(app, tailscaleProxy); err != nil {
			t.Fatal(err)
		}
		if tp := app.Settings().TrustedProxy; len(tp.Headers) != 1 || tp.Headers[0] != "X-Forwarded-For" || tp.UseLeftmostIP {
			t.Fatalf("trusted proxy = %+v", tp)
		}
		// The attacker (203.0.113.7) rotates a forged left part on every try.
		for i := 1; i <= 6; i++ {
			status := 400
			if i == 6 {
				status = 429
			}
			viaProxy(t, factory, "otpspoof0000000", fmt.Sprintf("10.9.%d.1, 203.0.113.7", i), status)
		}
		viaProxy(t, factory, "otpspoof0000000", "198.51.100.66, 203.0.113.7", 429)
		// Another client is not blocked, even if it forges the attacker's IP.
		viaProxy(t, factory, "otpother0000000", "198.51.100.9", 400)
		viaProxy(t, factory, "otpother0000000", "203.0.113.7, 198.51.100.9", 400)
	})

	t.Run("no trusted header: X-Forwarded-For is ignored", func(t *testing.T) {
		factory := sharedApp(t, w)
		app := factory(t)
		app.Settings().TrustedProxy.Headers = []string{"X-Forwarded-For"} // env must win
		if err := hubcore.ApplyTrustedProxy(app, envMap(nil)); err != nil {
			t.Fatal(err)
		}
		if h := app.Settings().TrustedProxy.Headers; len(h) != 0 {
			t.Fatalf("headers = %v, want none", h)
		}
		// Rotating the header does not escape the limit of the real address.
		for i := 1; i <= 6; i++ {
			status := 400
			if i == 6 {
				status = 429
			}
			viaProxy(t, factory, "otpdirect000000", fmt.Sprintf("198.51.100.%d", i), status)
		}
	})

	t.Run("invalid header name fails", func(t *testing.T) {
		app := w.App(t)
		defer app.Cleanup()
		err := hubcore.ApplyTrustedProxy(app, envMap(map[string]string{"HUB_TRUSTED_PROXY_HEADER": "X Forwarded: For"}))
		if err == nil {
			t.Fatal("want error")
		}
	})
}

// TestAdminPrivateOnly: the PocketBase dashboard and the superuser API are
// not reachable through Funnel (the public URL), only from the tailnet or
// from the VM console.
func TestAdminPrivateOnly(t *testing.T) {
	var suToken, suCollection string
	w := coretest.NewWorld(t, func(app core.App) error {
		su, err := hubcoreSuperuser(app)
		if err != nil {
			return err
		}
		suCollection = su.Collection().Id
		suToken, err = su.NewAuthToken()
		return err
	})
	// The dashboard route is only registered by `serve`; fake it here.
	factory := func(t testing.TB) *tests.TestApp {
		app := w.App(t)
		app.OnServe().BindFunc(func(se *core.ServeEvent) error {
			se.Router.GET("/_/{path...}", func(e *core.RequestEvent) error {
				return e.String(http.StatusOK, "pocketbase dashboard")
			})
			return se.Next()
		})
		return app
	}
	behindProxy := func(t testing.TB, app *tests.TestApp, _ *core.ServeEvent) {
		if err := hubcore.ApplyTrustedProxy(app, tailscaleProxy); err != nil {
			t.Fatal(err)
		}
	}
	funnel := map[string]string{"Tailscale-Funnel-Request": "?1"}
	with := func(h map[string]string, kv ...string) map[string]string {
		out := map[string]string{}
		for k, v := range h {
			out[k] = v
		}
		for i := 0; i+1 < len(kv); i += 2 {
			out[kv[i]] = kv[i+1]
		}
		return out
	}
	login := func() *strings.Reader {
		return coretest.Body(t, map[string]any{"identity": "root@example.test", "password": "root-password-123"})
	}
	hidden := []string{`"status":404`}

	coretest.Run(t, factory, []tests.ApiScenario{
		{Name: "funnel: dashboard hidden", Method: http.MethodGet, URL: "/_/", Headers: funnel,
			ExpectedStatus: 404, ExpectedContent: hidden, NotExpectedContent: []string{"pocketbase dashboard"}},
		{Name: "funnel: dashboard asset hidden", Method: http.MethodGet, URL: "/_/images/logo.svg", Headers: funnel,
			ExpectedStatus: 404, ExpectedContent: hidden},
		{Name: "private: dashboard", Method: http.MethodGet, URL: "/_/",
			ExpectedStatus: 200, ExpectedContent: []string{"pocketbase dashboard"}},

		{Name: "funnel: superuser login by name", Method: http.MethodPost,
			URL: "/api/collections/_superusers/auth-with-password", Body: login(), Headers: funnel,
			ExpectedStatus: 404, ExpectedContent: hidden, NotExpectedContent: []string{`"token"`}},
		{Name: "funnel: superuser login by collection id", Method: http.MethodPost,
			URL: "/api/collections/" + suCollection + "/auth-with-password", Body: login(), Headers: funnel,
			ExpectedStatus: 404, ExpectedContent: hidden, NotExpectedContent: []string{`"token"`}},
		{Name: "funnel: superuser OTP request", Method: http.MethodPost,
			URL: "/api/collections/_superusers/request-otp", Body: coretest.Body(t, map[string]any{"email": "root@example.test"}),
			Headers: funnel, ExpectedStatus: 404, ExpectedContent: hidden},
		// PocketBase resolves collection names case-insensitively.
		{Name: "funnel: superuser login, upper case name", Method: http.MethodPost,
			URL: "/api/collections/_SUPERUSERS/auth-with-password", Body: login(), Headers: funnel,
			ExpectedStatus: 404, ExpectedContent: hidden, NotExpectedContent: []string{`"token"`}},
		{Name: "funnel: superuser OTP request, mixed case name", Method: http.MethodPost,
			URL: "/api/collections/_SuperUsers/request-otp", Body: coretest.Body(t, map[string]any{"email": "root@example.test"}),
			Headers: funnel, ExpectedStatus: 404, ExpectedContent: hidden},
		{Name: "funnel: superuser password reset, mixed case name", Method: http.MethodPost,
			URL: "/api/collections/_superUsers/request-password-reset", Body: coretest.Body(t, map[string]any{"email": "root@example.test"}),
			Headers: funnel, ExpectedStatus: 404, ExpectedContent: hidden},
		{Name: "funnel: superuser auth methods, mixed case name", Method: http.MethodGet,
			URL: "/api/collections/_Superusers/auth-methods", Headers: funnel, ExpectedStatus: 404, ExpectedContent: hidden},
		{Name: "funnel: superuser records, mixed case name", Method: http.MethodGet,
			URL: "/api/collections/_SuperUsers/records", Headers: funnel, ExpectedStatus: 404, ExpectedContent: hidden},
		{Name: "funnel: superuser login, encoded name", Method: http.MethodPost,
			URL: "/api/collections/%5FSuperusers/auth-with-password", Body: login(), Headers: funnel,
			ExpectedStatus: 404, ExpectedContent: hidden, NotExpectedContent: []string{`"token"`}},
		{Name: "funnel: superuser files hidden", Method: http.MethodGet,
			URL: "/api/files/_SuperUsers/x/y.png", Headers: funnel, ExpectedStatus: 404, ExpectedContent: hidden},
		{Name: "private: superuser login, mixed case name", Method: http.MethodPost,
			URL: "/api/collections/_SuperUsers/auth-with-password", Body: login(),
			ExpectedStatus: 200, ExpectedContent: []string{`"token":"`}},
		{Name: "private: superuser login", Method: http.MethodPost,
			URL: "/api/collections/_superusers/auth-with-password", Body: login(),
			ExpectedStatus: 200, ExpectedContent: []string{`"token":"`}},

		{Name: "funnel: superuser token rejected", Method: http.MethodGet, URL: "/api/collections",
			Headers: with(funnel, "Authorization", suToken), ExpectedStatus: 403,
			ExpectedContent: []string{"red privada"}, NotExpectedContent: []string{`"items"`}},
		{Name: "funnel: settings hidden", Method: http.MethodGet, URL: "/api/settings",
			Headers: with(funnel, "Authorization", suToken), ExpectedStatus: 404, ExpectedContent: hidden},
		{Name: "funnel: backups hidden (file token in query)", Method: http.MethodGet, URL: "/api/backups/x.zip?token=abc",
			Headers: funnel, ExpectedStatus: 404, ExpectedContent: hidden},
		{Name: "funnel: logs hidden", Method: http.MethodGet, URL: "/api/logs", Headers: funnel,
			ExpectedStatus: 404, ExpectedContent: hidden},
		{Name: "private: superuser API", Method: http.MethodGet, URL: "/api/collections",
			Headers: map[string]string{"Authorization": suToken}, ExpectedStatus: 200, ExpectedContent: []string{`"items"`}},

		{Name: "funnel: health still public", Method: http.MethodGet, URL: "/api/health", Headers: funnel,
			ExpectedStatus: 200, ExpectedContent: []string{`"code":200`}},
		{Name: "funnel: members keep their API", Method: http.MethodGet,
			URL: "/api/collections/users/records/" + coretest.Alice, Headers: with(funnel, "Authorization", w.Auth(coretest.Alice)["Authorization"]),
			ExpectedStatus: 200, ExpectedContent: []string{`"id":"` + coretest.Alice + `"`}},
		{Name: "funnel: OTP login keeps working", Method: http.MethodPost, URL: requestOTPURL,
			Body: coretest.Body(t, map[string]any{"email": aliceEmail}), Headers: funnel, Delay: mailDelay,
			ExpectedStatus: 200, ExpectedContent: []string{`"otpId":"`}},

		// Behind the proxy, a public client address is treated as Funnel even
		// without the Funnel header (defence in depth).
		{Name: "proxy: public client IP hidden", Method: http.MethodGet, URL: "/_/",
			Headers: map[string]string{"X-Forwarded-For": "203.0.113.7"}, BeforeTestFunc: behindProxy,
			ExpectedStatus: 404, ExpectedContent: hidden},
		{Name: "proxy: forged private left part does not help", Method: http.MethodGet, URL: "/_/",
			Headers: map[string]string{"X-Forwarded-For": "100.64.1.1, 203.0.113.7"}, BeforeTestFunc: behindProxy,
			ExpectedStatus: 404, ExpectedContent: hidden},
		{Name: "proxy: tailnet IPv4", Method: http.MethodGet, URL: "/_/",
			Headers: map[string]string{"X-Forwarded-For": "100.101.102.103"}, BeforeTestFunc: behindProxy,
			ExpectedStatus: 200, ExpectedContent: []string{"pocketbase dashboard"}},
		{Name: "proxy: tailnet IPv6", Method: http.MethodGet, URL: "/_/",
			Headers: map[string]string{"X-Forwarded-For": "fd7a:115c:a1e0::1"}, BeforeTestFunc: behindProxy,
			ExpectedStatus: 200, ExpectedContent: []string{"pocketbase dashboard"}},
		{Name: "proxy: tailnet IP but Funnel header", Method: http.MethodGet, URL: "/_/",
			Headers: with(funnel, "X-Forwarded-For", "100.101.102.103"), BeforeTestFunc: behindProxy,
			ExpectedStatus: 404, ExpectedContent: hidden},
		{Name: "proxy: VM console (no forwarded header)", Method: http.MethodGet, URL: "/_/", BeforeTestFunc: behindProxy,
			ExpectedStatus: 200, ExpectedContent: []string{"pocketbase dashboard"}},
	})
}
