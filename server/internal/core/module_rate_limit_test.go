package core_test

import (
	"fmt"
	"net/http"
	"testing"

	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tests"

	"github.com/raultrujillo27/home-hub/server/internal/core/coretest"
)

const moduleTestURL = "/api/m/ratetest/ping"

// moduleCall is hubCall against a throwaway module route, since no module
// has its own /api/m/ routes yet.
func moduleCall(t *testing.T, factory func(testing.TB) *tests.TestApp, name string, headers map[string]string, ip string, status int, content string) {
	t.Helper()
	h := map[string]string{"X-Forwarded-For": ip}
	for k, v := range headers {
		h[k] = v
	}
	s := tests.ApiScenario{
		Name: name, Method: http.MethodGet, URL: moduleTestURL, Headers: h, ExpectedStatus: status, ExpectedContent: []string{content},
		BeforeTestFunc: func(t testing.TB, app *tests.TestApp, e *core.ServeEvent) {
			trustForwardedFor(t, app, e)
			e.Router.GET(moduleTestURL, func(re *core.RequestEvent) error {
				return re.JSON(http.StatusOK, map[string]any{"ok": true})
			})
		},
		TestAppFactory: factory, DisableTestAppCleanup: true,
	}
	s.Test(t)
}

// TestModuleRateLimitPerUser covers #55: signed-in requests to /api/m/* are
// limited per person (120 req / 60 s), with a budget separate from /api/hub/.
func TestModuleRateLimitPerUser(t *testing.T) {
	w := coretest.NewWorld(t, nil)
	factory := sharedApp(t, w)
	const ip = "10.0.11.1"
	for i := 1; i <= 120; i++ {
		moduleCall(t, factory, fmt.Sprintf("alice %d", i), w.Auth(coretest.Alice), ip, 200, `"ok":true`)
	}
	moduleCall(t, factory, "alice over her limit", w.Auth(coretest.Alice), ip, 429, tooMany)
	moduleCall(t, factory, "alice from another IP is still limited", w.Auth(coretest.Alice), "10.0.11.2", 429, tooMany)
	moduleCall(t, factory, "carol on the same IP is not", w.Auth(coretest.Carol), ip, 200, `"ok":true`)
	moduleCall(t, factory, "a guest on the same IP is not", nil, ip, 200, `"ok":true`)
	hubCall(t, factory, "alice keeps her /api/hub/ budget", http.MethodGet, householdsURL+"/"+coretest.HouseA+"/modules", nil, w.Auth(coretest.Alice), ip, 200, `"items"`)
}
