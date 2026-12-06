package assistant_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/pocketbase/pocketbase/tests"

	"github.com/raultrujillo27/home-hub/server/internal/core/coretest"
	"github.com/raultrujillo27/home-hub/server/internal/modules/assistant"
)

// CA-7: the assistant has no collections; its isolation is in the routes
// (session, membership, module enabled) and in confirm, which only accepts
// lists and people of the household (TestConfirmIsolation). Here: another
// household, no session, a platform admin without membership and the module
// disabled can use neither status, propose nor confirm, and the engine is
// never called; a member of A can.
func TestAssistantRouteIsolation(t *testing.T) {
	eng := newFakeEngine(t)
	w := world(t, assistant.Options{URL: eng.srv.URL})
	propose := `{"text":"compra leche"}`
	confirm := `{"items":[{"kind":"shopping","name":"Leche"}]}`
	type route struct{ method, path, body string }
	routes := []route{{http.MethodGet, "/status", ""}, {http.MethodPost, "/propose", propose}, {http.MethodPost, "/confirm", confirm}}
	unchanged := func(tb testing.TB, app *tests.TestApp, _ *http.Response) {
		for _, c := range []string{"shopping_items", "calendar_events", "chores_tasks", "activity"} {
			if n, err := app.CountRecords(c); err != nil || n != 0 {
				tb.Fatalf("%s: %d records (%v)", c, n, err)
			}
		}
		if n := eng.callCount(); n != 0 {
			tb.Fatalf("engine called %d times", n)
		}
	}
	var scenarios []tests.ApiScenario
	for _, r := range routes {
		mk := func(name, house, user string, status int, content []string) tests.ApiScenario {
			s := tests.ApiScenario{
				Name: r.path + ": " + name, Method: r.method, URL: base(house) + r.path,
				ExpectedStatus: status, ExpectedContent: content, AfterTestFunc: unchanged, TestAppFactory: w.App,
			}
			if r.body != "" {
				s.Body = strings.NewReader(r.body)
			}
			if user != "" {
				s.Headers = w.Auth(user)
			}
			return s
		}
		denied := []string{`"data":{}`}
		scenarios = append(scenarios,
			mk("anonymous", coretest.HouseA, "", 401, denied),
			mk("member of B on A", coretest.HouseA, coretest.Bob, 403, []string{"No tienes acceso a esta casa"}),
			mk("member of A on B (trap A+C)", coretest.HouseB, coretest.Carol, 403, []string{"No tienes acceso a esta casa"}),
			mk("platform admin without membership", coretest.HouseA, coretest.Admin, 403, []string{"No tienes acceso a esta casa"}),
			mk("assistant disabled in C", coretest.HouseC, coretest.Carol, 403, []string{"no está activado"}),
			mk("missing household", "nohouse00000000", coretest.Alice, 403, []string{"No tienes acceso a esta casa"}),
		)
	}
	scenarios = append(scenarios, tests.ApiScenario{
		Name: "member of A: status", Method: http.MethodGet, URL: base(coretest.HouseA) + "/status", Headers: w.Auth(coretest.Alice),
		ExpectedStatus: 200, ExpectedContent: []string{`"available":true`, `"busy":false`, `"modules":["shopping","calendar","chores"]`},
		TestAppFactory: w.App,
	})
	for _, s := range scenarios {
		s.Test(t)
	}
}
