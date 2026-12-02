package modules_test

import (
	"net/http"
	"testing"

	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tests"

	hubcore "github.com/raultrujillo27/home-hub/server/internal/core"
	"github.com/raultrujillo27/home-hub/server/internal/core/coretest"
	"github.com/raultrujillo27/home-hub/server/internal/modules"
)

// optFixture uses exdep and example only where they are enabled (#161).
type optFixture struct{ fixture }

func (optFixture) OptionalDependencies() []string { return []string{"exdep", "example"} }

func optWorld(t *testing.T, states map[string]map[string]bool) *coretest.World {
	w := newWorld(t, states)
	mods := append([]modules.Module{optFixture{fixture{"exopt", nil}}}, fixtures...)
	w.Register = func(app core.App) error { return modules.RegisterAll(app, mods) }
	return w
}

// Enabling a module with optional dependencies enables none of them, and
// disabling an optional dependency is never blocked.
func TestOptionalDependenciesDoNotCascade(t *testing.T) {
	w := optWorld(t, nil)
	app := shared(t, w)
	alice := w.Auth(coretest.Alice)
	put := func(name, id string, on bool, status int, after func(testing.TB, *tests.TestApp, *http.Response)) tests.ApiScenario {
		return tests.ApiScenario{Name: name, Method: http.MethodPut, URL: moduleURL(coretest.HouseA, id), Body: coretest.Body(t, body(t, on)), Headers: alice,
			ExpectedStatus: status, AfterTestFunc: after, TestAppFactory: app, DisableTestAppCleanup: true}
	}
	run(t, w, []tests.ApiScenario{
		put("enable exopt alone", "exopt", true, 200,
			all(enabledIs(coretest.HouseA, "exopt", true), enabledIs(coretest.HouseA, "exdep", false), enabledIs(coretest.HouseA, "example", false), moduleEvents(coretest.HouseA, "module_enabled", 1))),
		put("enable exdep", "exdep", true, 200, enabledIs(coretest.HouseA, "exdep", true)),
		put("disable optional dependency is allowed", "exdep", false, 200,
			all(enabledIs(coretest.HouseA, "exdep", false), enabledIs(coretest.HouseA, "exopt", true))),
	})
}

func TestModuleEnabledQuery(t *testing.T) {
	w := optWorld(t, map[string]map[string]bool{
		coretest.HouseA: {"exdep": true, "example": false},
		coretest.HouseB: {"example": true},
	})
	app := w.App(t)
	t.Cleanup(app.Cleanup)
	cases := []struct {
		house, module string
		want          bool
	}{
		{coretest.HouseA, "exdep", true},
		{coretest.HouseA, "example", false}, // row disabled
		{coretest.HouseA, "exopt", false},   // no row
		{coretest.HouseB, "example", true},
		{coretest.HouseB, "exdep", false},   // enabled only in another house
		{coretest.HouseC, "example", false}, // nothing in C
		{"nohouse00000000", "exdep", false}, // missing house
		{coretest.HouseA, "ghost", false},   // row of a module not in the binary
		{coretest.HouseA, "", false},
		{"", "exdep", false},
	}
	for _, c := range cases {
		got, err := hubcore.ModuleEnabled(app, c.house, c.module)
		if err != nil || got != c.want {
			t.Errorf("ModuleEnabled(%q, %q) = %v, %v; want %v", c.house, c.module, got, err, c.want)
		}
	}
}
