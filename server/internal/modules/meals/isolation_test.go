package meals_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"

	"github.com/raultrujillo27/home-hub/server/internal/core/coretest"
	"github.com/raultrujillo27/home-hub/server/internal/modules/meals"
)

func enableAll(t testing.TB, app core.App) {
	enable(t, app, map[string]bool{coretest.HouseA: true, coretest.HouseB: true, coretest.HouseC: true})
}

func TestMealsRecipesIsolation(t *testing.T) {
	coretest.AssertIsolation(t, coretest.Case{
		Collection: "meals_recipes",
		Fields:     map[string]any{"title": "Lentejas", "servings": 4},
		Setup:      func(app core.App) error { enableAll(t, app); return nil },
		Register:   register,
	})
}

func TestMealsMenuEntriesIsolation(t *testing.T) {
	coretest.AssertIsolation(t, coretest.Case{
		Collection: "meals_menu_entries",
		Fields:     map[string]any{"day": "2026-11-30 11:00:00.000Z", "slot": "lunch", "text": "Sobras", "servings": 2},
		Setup:      func(app core.App) error { enableAll(t, app); return nil },
		Register:   register,
	})
}

// Module disabled in A: nothing is readable or writable (generic API, /api/m
// and the photo), and everything is back intact after re-enabling.
func TestMealsDisabledBlocksEverything(t *testing.T) {
	w := mealsWorld(t, false)
	a := newAPI(t, w)
	alice := coretest.Alice
	a.entry("entrya000000000", coretest.HouseA, "2026-11-30", "lunch", 0, recipeLentejasA, "", 4)

	for _, url := range []string{recipesURL, entriesURL} {
		if status, body := a.do(http.MethodGet, url, alice, nil); status != 200 || !strings.Contains(body, `"totalItems":0`) {
			t.Fatalf("list %s while disabled: %d %s", url, status, body)
		}
	}
	for _, url := range []string{recipesURL + "/" + recipeLentejasA, entriesURL + "/entrya000000000"} {
		if status, _ := a.do(http.MethodGet, url, alice, nil); status != 404 {
			t.Fatalf("view %s while disabled: %d", url, status)
		}
		if status, _ := a.do(http.MethodPatch, url, alice, map[string]any{"title": "X", "text": "X"}); status != 404 {
			t.Fatalf("update %s while disabled: %d", url, status)
		}
		if status, _ := a.do(http.MethodDelete, url, alice, nil); status != 404 {
			t.Fatalf("delete %s while disabled: %d", url, status)
		}
	}
	if status, _ := a.do(http.MethodPost, recipesURL, alice, map[string]any{"household": coretest.HouseA, "title": "X", "servings": 2}); status != 400 {
		t.Fatalf("create recipe while disabled: %d", status)
	}
	if status, _ := a.do(http.MethodPost, entriesURL, alice, map[string]any{"household": coretest.HouseA, "day": "2026-11-30", "slot": "dinner", "text": "X"}); status != 400 {
		t.Fatalf("create entry while disabled: %d", status)
	}
	notEnabled := "Este módulo no está activado en esta casa"
	for _, r := range mealsRoutes() {
		status, body := a.do(r.method, routeURL(coretest.HouseA, r.rest), alice, r.body)
		if status != 403 || !strings.Contains(body, notEnabled) {
			t.Fatalf("%s %s while disabled: %d %s", r.method, r.rest, status, body)
		}
	}
	if a.count("meals_recipes", dbx.HashExp{"household": coretest.HouseA}) != 2 || a.count("meals_menu_entries", nil) != 1 ||
		a.record("meals_recipes", recipeLentejasA).GetString("title") != "Lentejas" {
		t.Fatal("data changed while disabled")
	}

	if status, body := a.do(http.MethodPut, "/api/hub/households/"+coretest.HouseA+"/modules/meals", alice, map[string]any{"enabled": true}); status != 200 {
		t.Fatalf("re-enable: %d %s", status, body)
	}
	if status, body := a.do(http.MethodGet, recipesURL+"/"+recipeLentejasA, alice, nil); status != 200 || !strings.Contains(body, "Lentejas") {
		t.Fatalf("recipe after re-enable: %d %s", status, body)
	}
	if status, body := a.do(http.MethodGet, entriesURL, alice, nil); status != 200 || !strings.Contains(body, `"totalItems":1`) {
		t.Fatalf("menu after re-enable: %d %s", status, body)
	}
}

type route struct {
	method, rest string
	body         any
}

func mealsRoutes() []route {
	return []route{
		{http.MethodGet, "/tags", nil},
		{http.MethodGet, "/shopping-preview?from=2026-11-30&to=2026-12-06", nil},
		{http.MethodPost, "/send-to-shopping", map[string]any{"items": []map[string]any{{"name": "Sal"}}}},
		{http.MethodPost, "/menu/copy-week", map[string]any{"week": "2026-11-30"}},
	}
}

func TestMealsRoutesAuth(t *testing.T) {
	w := mealsWorld(t, true)
	a := newAPI(t, w)
	noAccess := "No tienes acceso a esta casa"
	items, entries := a.count("shopping_items", nil), a.count("meals_menu_entries", nil)
	for _, r := range mealsRoutes() {
		if status, _ := a.do(r.method, routeURL(coretest.HouseB, r.rest), "", r.body); status != 401 {
			t.Fatalf("anonymous %s %s: %d", r.method, r.rest, status)
		}
		for _, user := range []string{coretest.Alice, coretest.Carol, coretest.Admin} {
			status, body := a.do(r.method, routeURL(coretest.HouseB, r.rest), user, r.body)
			if status != 403 || !strings.Contains(body, noAccess) {
				t.Fatalf("%s on B %s %s: %d %s", user, r.method, r.rest, status, body)
			}
		}
	}
	if a.count("shopping_items", nil) != items || a.count("meals_menu_entries", nil) != entries {
		t.Fatal("data changed by denied routes")
	}
}

// Activating meals activates shopping; shopping cannot be disabled while
// meals is enabled.
func TestMealsDependsOnShopping(t *testing.T) {
	if deps := (meals.Module{}).Dependencies(); !slices.Equal(deps, []string{"shopping"}) {
		t.Fatalf("Dependencies = %v", deps)
	}
	w := mealsWorld(t, true)
	a := newAPI(t, w)
	carol := coretest.Carol // owner of C, where nothing is enabled
	if status, body := a.do(http.MethodPut, "/api/hub/households/"+coretest.HouseC+"/modules/meals", carol, map[string]any{"enabled": true}); status != 200 {
		t.Fatalf("enable meals in C: %d %s", status, body)
	}
	if n := a.count("household_modules", dbx.HashExp{"household": coretest.HouseC, "module_id": "shopping", "enabled": true}); n != 1 {
		t.Fatal("enabling meals must enable shopping")
	}
	if status, body := a.do(http.MethodPut, "/api/hub/households/"+coretest.HouseC+"/modules/shopping", carol, map[string]any{"enabled": false}); status != 400 || !strings.Contains(body, "meals") {
		t.Fatalf("disable shopping with meals enabled: %d %s", status, body)
	}
}

// meals uses only the public API of shopping (shopping.Service and its
// types) and never reads its collections.
func TestMealsUsesOnlyShoppingService(t *testing.T) {
	const modPrefix = "github.com/raultrujillo27/home-hub/server/internal/modules"
	allowed := []string{"Service", "NewService", "AddItemsInput", "NewItem", "List", "PendingItem", "ID"}
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	checked := 0
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		src, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		f, err := parser.ParseFile(fset, name, src, 0)
		if err != nil {
			t.Fatal(err)
		}
		checked++
		alias := ""
		for _, imp := range f.Imports {
			path, _ := strconv.Unquote(imp.Path.Value)
			switch {
			case path == modPrefix+"/shopping":
				alias = "shopping"
				if imp.Name != nil {
					alias = imp.Name.Name
				}
			case path == modPrefix:
			case strings.HasPrefix(path, modPrefix+"/") && path != modPrefix+"/meals":
				t.Errorf("%s imports another module's package %q", name, path)
			}
		}
		ast.Inspect(f, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.SelectorExpr:
				if id, ok := n.X.(*ast.Ident); ok && alias != "" && id.Name == alias && !slices.Contains(allowed, n.Sel.Name) {
					t.Errorf("%s uses shopping.%s (only the public Service is allowed)", fset.Position(n.Pos()), n.Sel.Name)
				}
			case *ast.BasicLit:
				if n.Kind == token.STRING && strings.Contains(n.Value, "shopping_") {
					t.Errorf("%s names a shopping collection: %s", fset.Position(n.Pos()), n.Value)
				}
			}
			return true
		})
	}
	if checked == 0 {
		t.Fatal("no source files checked")
	}
}
