package modules_test

import (
	"net/http"
	"testing"

	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tests"

	"github.com/raultrujillo27/home-hub/server/internal/core/coretest"
	"github.com/raultrujillo27/home-hub/server/internal/core/rules"
	"github.com/raultrujillo27/home-hub/server/internal/modules"
)

// Test-only fixture modules (never shipped): exdeep -> example -> exdep.
// "example" mounts a protected route and owns the example_items collection.
type fixture struct {
	id   string
	deps []string
}

func (f fixture) ID() string             { return f.id }
func (f fixture) Dependencies() []string { return f.deps }
func (f fixture) Register(app core.App) error {
	if f.id != "example" {
		return nil
	}
	app.OnServe().BindFunc(func(se *core.ServeEvent) error {
		modules.Routes(se, "example").GET("/ping", func(e *core.RequestEvent) error {
			return e.JSON(http.StatusOK, map[string]any{"pong": e.Request.PathValue("householdId")})
		})
		return se.Next()
	})
	return nil
}

var fixtures = []modules.Module{
	fixture{"exdeep", []string{"example"}},
	fixture{"example", []string{"exdep"}},
	fixture{"exdep", nil},
}

const (
	itemA      = "itema0000000000"
	noHouse    = "nohouse00000000"
	itemsURL   = "/api/collections/example_items/records"
	noAccess   = "No tienes acceso a esta casa"
	notEnabled = "Este módulo no está activado en esta casa"
)

func modulesURL(house string) string { return "/api/hub/households/" + house + "/modules" }

func moduleURL(house, id string) string { return modulesURL(house) + "/" + id }

func pingURL(house string) string { return "/api/m/example/households/" + house + "/ping" }

// newWorld seeds example_items (rules.ModuleMember) with one item in house A,
// a row for "ghost" (a module no longer in the binary) and the given states.
func newWorld(t *testing.T, states map[string]map[string]bool) *coretest.World {
	w := coretest.NewWorld(t, func(app core.App) error {
		households, err := app.FindCollectionByNameOrId("households")
		if err != nil {
			return err
		}
		c := core.NewBaseCollection("example_items")
		c.Fields.Add(
			&core.RelationField{Name: "household", CollectionId: households.Id, Required: true, MaxSelect: 1, CascadeDelete: true},
			&core.TextField{Name: "title"},
		)
		rule := rules.ModuleMember("household", "example")
		c.ListRule, c.ViewRule, c.CreateRule, c.UpdateRule, c.DeleteRule = &rule, &rule, &rule, &rule, &rule
		if err := app.Save(c); err != nil {
			return err
		}
		coretest.Save(t, app, "example_items", itemA, map[string]any{"household": coretest.HouseA, "title": "dato"})
		coretest.Save(t, app, "household_modules", "", map[string]any{"household": coretest.HouseA, "module_id": "ghost", "enabled": true})
		for house, mods := range states {
			for id, on := range mods {
				coretest.Save(t, app, "household_modules", "", map[string]any{"household": house, "module_id": id, "enabled": on})
			}
		}
		return nil
	})
	w.Register = func(app core.App) error { return modules.RegisterAll(app, fixtures) }
	return w
}

func run(t *testing.T, w *coretest.World, scenarios []tests.ApiScenario) {
	t.Helper()
	coretest.Run(t, w.App, scenarios)
}

// shared returns one app for several scenarios (state carries over).
func shared(t *testing.T, w *coretest.World) func(testing.TB) *tests.TestApp {
	app := w.App(t)
	t.Cleanup(app.Cleanup)
	return func(testing.TB) *tests.TestApp { return app }
}

func enabledIs(house, id string, want bool) func(testing.TB, *tests.TestApp, *http.Response) {
	return func(t testing.TB, app *tests.TestApp, _ *http.Response) {
		t.Helper()
		r, err := app.FindFirstRecordByFilter("household_modules", "household = {:h} && module_id = {:m}", dbx.Params{"h": house, "m": id})
		got := err == nil && r.GetBool("enabled")
		if got != want {
			t.Fatalf("%s in %s enabled = %v, want %v (err %v)", id, house, got, want, err)
		}
	}
}

func moduleEvents(house, action string, want int) func(testing.TB, *tests.TestApp, *http.Response) {
	return func(t testing.TB, app *tests.TestApp, _ *http.Response) {
		t.Helper()
		n, err := app.CountRecords("activity", dbx.HashExp{"household": house, "action": action, "module_id": "", "ref_collection": "modules"})
		if err != nil {
			t.Fatal(err)
		}
		if int(n) != want {
			t.Fatalf("%s events = %d, want %d", action, n, want)
		}
	}
}

func all(fns ...func(testing.TB, *tests.TestApp, *http.Response)) func(testing.TB, *tests.TestApp, *http.Response) {
	return func(t testing.TB, app *tests.TestApp, res *http.Response) {
		for _, f := range fns {
			f(t, app, res)
		}
	}
}

func body(t *testing.T, enabled bool) map[string]any { return map[string]any{"enabled": enabled} }

func TestListHouseholdModules(t *testing.T) {
	w := newWorld(t, map[string]map[string]bool{coretest.HouseA: {"exdep": true}})
	run(t, w, []tests.ApiScenario{
		{Name: "anonymous", Method: http.MethodGet, URL: modulesURL(coretest.HouseA), ExpectedStatus: 401, ExpectedContent: []string{`"data":{}`}},
		{Name: "other house", Method: http.MethodGet, URL: modulesURL(coretest.HouseA), Headers: w.Auth(coretest.Bob), ExpectedStatus: 403, ExpectedContent: []string{noAccess}},
		{Name: "missing house same answer", Method: http.MethodGet, URL: modulesURL(noHouse), Headers: w.Auth(coretest.Bob), ExpectedStatus: 403, ExpectedContent: []string{noAccess}},
		{Name: "member lists registered modules, ghost ignored", Method: http.MethodGet, URL: modulesURL(coretest.HouseA), Headers: w.Auth(coretest.Carol), ExpectedStatus: 200,
			ExpectedContent: []string{
				`{"id":"exdep","dependencies":[],"enabled":true,"settings":null}`,
				`{"id":"example","dependencies":["exdep"],"enabled":false,"settings":null}`,
				`{"id":"exdeep","dependencies":["example"],"enabled":false,"settings":null}`,
			},
			NotExpectedContent: []string{"ghost"}},
		{Name: "platform admin", Method: http.MethodGet, URL: modulesURL(coretest.HouseB), Headers: w.Auth(coretest.Admin), ExpectedStatus: 200, ExpectedContent: []string{`"id":"exdep","dependencies":[],"enabled":false`}},
		{Name: "platform admin missing house", Method: http.MethodGet, URL: modulesURL(noHouse), Headers: w.Auth(coretest.Admin), ExpectedStatus: 404},
	})
}

func TestSetHouseholdModulePermissions(t *testing.T) {
	w := newWorld(t, nil)
	run(t, w, []tests.ApiScenario{
		{Name: "anonymous", Method: http.MethodPut, URL: moduleURL(coretest.HouseA, "exdep"), Body: coretest.Body(t, body(t, true)), ExpectedStatus: 401, AfterTestFunc: enabledIs(coretest.HouseA, "exdep", false)},
		{Name: "member", Method: http.MethodPut, URL: moduleURL(coretest.HouseA, "exdep"), Body: coretest.Body(t, body(t, true)), Headers: w.Auth(coretest.Carol), ExpectedStatus: 403, ExpectedContent: []string{"No tienes permiso"}, AfterTestFunc: enabledIs(coretest.HouseA, "exdep", false)},
		{Name: "other house owner", Method: http.MethodPut, URL: moduleURL(coretest.HouseA, "exdep"), Body: coretest.Body(t, body(t, true)), Headers: w.Auth(coretest.Bob), ExpectedStatus: 403, AfterTestFunc: enabledIs(coretest.HouseA, "exdep", false)},
		{Name: "missing house same 403", Method: http.MethodPut, URL: moduleURL(noHouse, "exdep"), Body: coretest.Body(t, body(t, true)), Headers: w.Auth(coretest.Bob), ExpectedStatus: 403},
		{Name: "admin missing house", Method: http.MethodPut, URL: moduleURL(noHouse, "exdep"), Body: coretest.Body(t, body(t, true)), Headers: w.Auth(coretest.Admin), ExpectedStatus: 404},
		{Name: "unknown module", Method: http.MethodPut, URL: moduleURL(coretest.HouseA, "ghost"), Body: coretest.Body(t, body(t, true)), Headers: w.Auth(coretest.Alice), ExpectedStatus: 404, ExpectedContent: []string{"Ese módulo no existe"}, AfterTestFunc: countIsZero("activity")},
		{Name: "missing enabled", Method: http.MethodPut, URL: moduleURL(coretest.HouseA, "exdep"), Body: coretest.Body(t, map[string]any{}), Headers: w.Auth(coretest.Alice), ExpectedStatus: 400},
		{Name: "owner enables", Method: http.MethodPut, URL: moduleURL(coretest.HouseA, "exdep"), Body: coretest.Body(t, body(t, true)), Headers: w.Auth(coretest.Alice), ExpectedStatus: 200,
			ExpectedContent: []string{`{"id":"exdep","dependencies":[],"enabled":true,"settings":null}`},
			AfterTestFunc:   all(enabledIs(coretest.HouseA, "exdep", true), moduleEvents(coretest.HouseA, "module_enabled", 1))},
		{Name: "admin enables without membership", Method: http.MethodPut, URL: moduleURL(coretest.HouseB, "exdep"), Body: coretest.Body(t, body(t, true)), Headers: w.Auth(coretest.Admin), ExpectedStatus: 200, AfterTestFunc: enabledIs(coretest.HouseB, "exdep", true)},
	})
}

func TestSetHouseholdModuleDependencies(t *testing.T) {
	w := newWorld(t, nil)
	app := shared(t, w)
	alice := w.Auth(coretest.Alice)
	put := func(name, id string, on bool, status int, after func(testing.TB, *tests.TestApp, *http.Response), content ...string) tests.ApiScenario {
		return tests.ApiScenario{Name: name, Method: http.MethodPut, URL: moduleURL(coretest.HouseA, id), Body: coretest.Body(t, body(t, on)), Headers: alice,
			ExpectedStatus: status, ExpectedContent: content, AfterTestFunc: after, TestAppFactory: app, DisableTestAppCleanup: true}
	}
	run(t, w, []tests.ApiScenario{
		put("enable activates inactive dependencies (D1)", "exdeep", true, 200,
			all(enabledIs(coretest.HouseA, "exdeep", true), enabledIs(coretest.HouseA, "example", true), enabledIs(coretest.HouseA, "exdep", true), moduleEvents(coretest.HouseA, "module_enabled", 3)),
			`"id":"exdeep","dependencies":["example"],"enabled":true`, `"id":"exdep","dependencies":[],"enabled":true`),
		put("enable is idempotent", "exdeep", true, 200, moduleEvents(coretest.HouseA, "module_enabled", 3)),
		put("disable dependency of active modules is blocked (D2)", "exdep", false, 400,
			all(enabledIs(coretest.HouseA, "exdep", true), moduleEvents(coretest.HouseA, "module_disabled", 0)),
			"No se puede desactivar", "example"),
		put("disable middle module blocked by exdeep", "example", false, 400, enabledIs(coretest.HouseA, "example", true), "exdeep"),
		put("disable leaf", "exdeep", false, 200, all(enabledIs(coretest.HouseA, "exdeep", false), moduleEvents(coretest.HouseA, "module_disabled", 1)), `"id":"exdeep","dependencies":["example"],"enabled":false`),
		put("disable example", "example", false, 200, enabledIs(coretest.HouseA, "example", false)),
		put("disable exdep now allowed", "exdep", false, 200, all(enabledIs(coretest.HouseA, "exdep", false), moduleEvents(coretest.HouseA, "module_disabled", 3))),
		put("disable is idempotent", "exdep", false, 200, moduleEvents(coretest.HouseA, "module_disabled", 3)),
		put("re-enable reuses the row", "exdep", true, 200, func(t testing.TB, app *tests.TestApp, _ *http.Response) {
			n, err := app.CountRecords("household_modules", dbx.HashExp{"household": coretest.HouseA, "module_id": "exdep"})
			if err != nil || n != 1 {
				t.Fatalf("rows = %d (%v), want 1", n, err)
			}
		}),
	})
}

func countIsZero(collection string) func(testing.TB, *tests.TestApp, *http.Response) {
	return func(t testing.TB, app *tests.TestApp, _ *http.Response) {
		t.Helper()
		if n, err := app.CountRecords(collection); err != nil || n != 0 {
			t.Fatalf("%s = %d (%v), want 0", collection, n, err)
		}
	}
}

func TestModuleRoutesMiddleware(t *testing.T) {
	disabled := newWorld(t, map[string]map[string]bool{
		coretest.HouseA: {"example": false, "exdep": true},
		coretest.HouseB: {"example": true},
		coretest.HouseC: {"example": true},
	})
	run(t, disabled, []tests.ApiScenario{
		{Name: "anonymous 401", Method: http.MethodGet, URL: pingURL(coretest.HouseA), ExpectedStatus: 401},
		{Name: "other house 403", Method: http.MethodGet, URL: pingURL(coretest.HouseA), Headers: disabled.Auth(coretest.Bob), ExpectedStatus: 403, ExpectedContent: []string{noAccess}},
		{Name: "missing house same 403", Method: http.MethodGet, URL: pingURL(noHouse), Headers: disabled.Auth(coretest.Bob), ExpectedStatus: 403, ExpectedContent: []string{noAccess}},
		{Name: "admin without membership 403", Method: http.MethodGet, URL: pingURL(coretest.HouseA), Headers: disabled.Auth(coretest.Admin), ExpectedStatus: 403, ExpectedContent: []string{noAccess}},
		{Name: "member with module disabled 403 (enabled in their other house)", Method: http.MethodGet, URL: pingURL(coretest.HouseA), Headers: disabled.Auth(coretest.Carol), ExpectedStatus: 403, ExpectedContent: []string{notEnabled}},
		{Name: "member of enabled house 200", Method: http.MethodGet, URL: pingURL(coretest.HouseC), Headers: disabled.Auth(coretest.Carol), ExpectedStatus: 200, ExpectedContent: []string{`"pong":"` + coretest.HouseC + `"`}},
	})
	noRow := newWorld(t, nil)
	run(t, noRow, []tests.ApiScenario{
		{Name: "member without row 403", Method: http.MethodGet, URL: pingURL(coretest.HouseA), Headers: noRow.Auth(coretest.Alice), ExpectedStatus: 403, ExpectedContent: []string{notEnabled}},
	})
	enabled := newWorld(t, map[string]map[string]bool{coretest.HouseA: {"example": true, "exdep": true}})
	run(t, enabled, []tests.ApiScenario{
		{Name: "member with module enabled 200", Method: http.MethodGet, URL: pingURL(coretest.HouseA), Headers: enabled.Auth(coretest.Carol), ExpectedStatus: 200, ExpectedContent: []string{`"pong":"` + coretest.HouseA + `"`}},
	})
}

func itemIntact(t testing.TB, app *tests.TestApp, _ *http.Response) {
	t.Helper()
	r, err := app.FindRecordById("example_items", itemA)
	if err != nil || r.GetString("title") != "dato" || r.GetString("household") != coretest.HouseA {
		t.Fatalf("item changed or lost: %v", err)
	}
	if n, err := app.CountRecords("example_items"); err != nil || n != 1 {
		t.Fatalf("items = %d (%v), want 1", n, err)
	}
}

func TestModuleMemberRuleBlocksDisabledModule(t *testing.T) {
	newItem := map[string]any{"household": coretest.HouseA, "title": "nuevo"}
	for name, states := range map[string]map[string]map[string]bool{
		"disabled row": {coretest.HouseA: {"example": false, "exdep": true}},
		"no row":       {coretest.HouseA: {"exdep": true}},
		// Carol belongs to A and C: the module enabled in C must not open A.
		"enabled only in another house of the user": {coretest.HouseA: {"example": false}, coretest.HouseC: {"example": true}},
	} {
		w := newWorld(t, states)
		carol := w.Auth(coretest.Carol)
		run(t, w, []tests.ApiScenario{
			{Name: name + ": list hides", Method: http.MethodGet, URL: itemsURL, Headers: carol, ExpectedStatus: 200, ExpectedContent: []string{`"totalItems":0`}},
			{Name: name + ": view", Method: http.MethodGet, URL: itemsURL + "/" + itemA, Headers: carol, ExpectedStatus: 404},
			{Name: name + ": create", Method: http.MethodPost, URL: itemsURL, Body: coretest.Body(t, newItem), Headers: carol, ExpectedStatus: 400, AfterTestFunc: itemIntact},
			{Name: name + ": update", Method: http.MethodPatch, URL: itemsURL + "/" + itemA, Body: coretest.Body(t, map[string]any{"title": "x"}), Headers: carol, ExpectedStatus: 404, AfterTestFunc: itemIntact},
			{Name: name + ": delete", Method: http.MethodDelete, URL: itemsURL + "/" + itemA, Headers: w.Auth(coretest.Alice), ExpectedStatus: 404, AfterTestFunc: itemIntact},
		})
	}

	// Enabled: full access; moving into a house where it is disabled fails.
	w := newWorld(t, map[string]map[string]bool{coretest.HouseA: {"example": true, "exdep": true}})
	run(t, w, []tests.ApiScenario{
		{Name: "enabled: list", Method: http.MethodGet, URL: itemsURL, Headers: w.Auth(coretest.Carol), ExpectedStatus: 200, ExpectedContent: []string{itemA}},
		{Name: "enabled: create", Method: http.MethodPost, URL: itemsURL, Body: coretest.Body(t, newItem), Headers: w.Auth(coretest.Carol), ExpectedStatus: 200},
		{Name: "enabled: update", Method: http.MethodPatch, URL: itemsURL + "/" + itemA, Body: coretest.Body(t, map[string]any{"title": "x"}), Headers: w.Auth(coretest.Carol), ExpectedStatus: 200},
		{Name: "enabled: delete", Method: http.MethodDelete, URL: itemsURL + "/" + itemA, Headers: w.Auth(coretest.Carol), ExpectedStatus: 204},
		{Name: "enabled: move to own house without module", Method: http.MethodPatch, URL: itemsURL + "/" + itemA, Body: coretest.Body(t, map[string]any{"household": coretest.HouseC}), Headers: w.Auth(coretest.Carol), ExpectedStatus: 404, AfterTestFunc: itemIntact},
	})

	// Disable and re-enable through the route: the data comes back untouched.
	app := shared(t, w)
	step := func(s tests.ApiScenario) tests.ApiScenario {
		s.TestAppFactory, s.DisableTestAppCleanup = app, true
		return s
	}
	run(t, w, []tests.ApiScenario{
		step(tests.ApiScenario{Name: "toggle: disable example", Method: http.MethodPut, URL: moduleURL(coretest.HouseA, "example"), Body: coretest.Body(t, body(t, false)), Headers: w.Auth(coretest.Alice), ExpectedStatus: 200}),
		step(tests.ApiScenario{Name: "toggle: hidden while disabled", Method: http.MethodGet, URL: itemsURL + "/" + itemA, Headers: w.Auth(coretest.Carol), ExpectedStatus: 404, AfterTestFunc: itemIntact}),
		step(tests.ApiScenario{Name: "toggle: enable example", Method: http.MethodPut, URL: moduleURL(coretest.HouseA, "example"), Body: coretest.Body(t, body(t, true)), Headers: w.Auth(coretest.Alice), ExpectedStatus: 200}),
		step(tests.ApiScenario{Name: "toggle: visible again", Method: http.MethodGet, URL: itemsURL + "/" + itemA, Headers: w.Auth(coretest.Carol), ExpectedStatus: 200, ExpectedContent: []string{`"title":"dato"`}}),
	})
}
