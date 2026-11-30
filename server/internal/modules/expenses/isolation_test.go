package expenses_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"

	"github.com/raultrujillo27/home-hub/server/internal/core/coretest"
)

const fixtureCategory = "catfixture00000"

func enableAll(t testing.TB, app core.App) {
	enable(t, app, map[string]bool{coretest.HouseA: true, coretest.HouseB: true, coretest.HouseC: true})
}

// The name of a category is unique per household, and AssertIsolation creates
// a record in A with the same fields it seeded: the seed app (and only it)
// renames the seeded records so that the member's create does not collide.
func TestExpenseCategoriesIsolation(t *testing.T) {
	coretest.AssertIsolation(t, coretest.Case{
		Collection: "expense_categories",
		Fields:     map[string]any{"name": "Mascotas", "icon": "🐶", "order": 10},
		Setup: func(app core.App) error {
			enableAll(t, app)
			app.OnRecordCreate("expense_categories").BindFunc(func(e *core.RecordEvent) error {
				e.Record.Set("name", "Semilla "+e.Record.Id)
				return e.Next()
			})
			return nil
		},
		Register: register,
	})
}

// The fixture category belongs to house A; the category/household check is a
// backend hook, covered in TestEntryCrossHouseReferences.
func TestExpenseEntriesIsolation(t *testing.T) {
	coretest.AssertIsolation(t, coretest.Case{
		Collection: "expense_entries",
		Fields: map[string]any{
			"category": fixtureCategory, "amount": 1250, "description": "Mercadona",
			"date": "2026-11-15 11:00:00.000Z",
		},
		Setup: func(app core.App) error {
			enableAll(t, app)
			coretest.Save(t, app, "expense_categories", fixtureCategory, map[string]any{"household": coretest.HouseA, "name": "Supermercado"})
			return nil
		},
		Register: register,
	})
}

// Module disabled in A: nothing is readable or writable (generic API and
// /api/m), and the data is back intact after re-enabling, with no duplicated
// default categories.
func TestExpensesDisabledBlocksEverything(t *testing.T) {
	w := expensesWorld(t, false)
	a := newAPI(t, w)
	alice := coretest.Alice

	for _, url := range []string{categoriesURL, entriesURL} {
		if status, body := a.do(http.MethodGet, url, alice, nil); status != 200 || !strings.Contains(body, `"totalItems":0`) {
			t.Fatalf("list %s while disabled: %d %s", url, status, body)
		}
	}
	if status, _ := a.do(http.MethodGet, entriesURL+"/"+entryA1, alice, nil); status != 404 {
		t.Fatalf("view entry while disabled: %d", status)
	}
	if status, _ := a.do(http.MethodGet, categoriesURL+"/"+catSuperA, alice, nil); status != 404 {
		t.Fatalf("view category while disabled: %d", status)
	}
	if status, _ := a.do(http.MethodPost, entriesURL, alice, newEntry(nil)); status != 400 {
		t.Fatalf("create entry while disabled: %d", status)
	}
	if status, _ := a.do(http.MethodPost, categoriesURL, alice, map[string]any{"household": coretest.HouseA, "name": "Nueva"}); status != 400 {
		t.Fatalf("create category while disabled: %d", status)
	}
	if status, _ := a.do(http.MethodPatch, entriesURL+"/"+entryA1, alice, map[string]any{"amount": 1}); status != 404 {
		t.Fatalf("update entry while disabled: %d", status)
	}
	if status, _ := a.do(http.MethodPatch, categoriesURL+"/"+catOcioA, alice, map[string]any{"name": "X"}); status != 404 {
		t.Fatalf("rename category while disabled: %d", status)
	}
	if status, _ := a.do(http.MethodDelete, entriesURL+"/"+entryA1, alice, nil); status != 404 {
		t.Fatalf("delete entry while disabled: %d", status)
	}
	if status, _ := a.do(http.MethodDelete, categoriesURL+"/"+catOcioA, alice, nil); status != 404 {
		t.Fatalf("delete category while disabled: %d", status)
	}
	notEnabled := "Este módulo no está activado en esta casa"
	for _, r := range []struct{ method, url string }{
		{http.MethodGet, routeURL(coretest.HouseA, "/report")},
		{http.MethodGet, routeURL(coretest.HouseA, "/export.csv")},
		{http.MethodDelete, routeURL(coretest.HouseA, "/categories/"+catOcioA)},
	} {
		status, body := a.do(r.method, r.url, alice, nil)
		if status != 403 || !strings.Contains(body, notEnabled) {
			t.Fatalf("%s %s while disabled: %d %s", r.method, r.url, status, body)
		}
	}
	if a.count("expense_entries", dbx.HashExp{"household": coretest.HouseA}) != 3 || a.count("expense_categories", dbx.HashExp{"household": coretest.HouseA}) != 3 {
		t.Fatal("data changed while disabled")
	}

	// Re-enable: data is back, intact, and no default category is duplicated.
	if status, body := a.do(http.MethodPut, "/api/hub/households/"+coretest.HouseA+"/modules/expenses", alice, map[string]any{"enabled": true}); status != 200 {
		t.Fatalf("re-enable: %d %s", status, body)
	}
	if status, body := a.do(http.MethodGet, entriesURL+"/"+entryA1, alice, nil); status != 200 || !strings.Contains(body, `"amount":4520`) {
		t.Fatalf("entry after re-enable: %d %s", status, body)
	}
	if n := a.count("expense_categories", dbx.HashExp{"household": coretest.HouseA}); n != 3 {
		t.Fatalf("categories after re-enable = %d, want 3", n)
	}
}

func TestExpensesRoutesAuth(t *testing.T) {
	w := expensesWorld(t, true)
	a := newAPI(t, w)
	noAccess := "No tienes acceso a esta casa"
	routes := []struct{ method, url string }{
		{http.MethodGet, "/report"},
		{http.MethodGet, "/report?year=2026"},
		{http.MethodGet, "/export.csv"},
		{http.MethodDelete, "/categories/" + catSuperB},
	}
	for _, r := range routes {
		if status, _ := a.do(r.method, routeURL(coretest.HouseB, r.url), "", nil); status != 401 {
			t.Fatalf("anonymous %s %s: %d", r.method, r.url, status)
		}
		for _, user := range []string{coretest.Alice, coretest.Carol, coretest.Admin} {
			status, body := a.do(r.method, routeURL(coretest.HouseB, r.url), user, nil)
			if status != 403 || !strings.Contains(body, noAccess) {
				t.Fatalf("%s on B %s %s: %d %s", user, r.method, r.url, status, body)
			}
		}
	}
	// A category of another house cannot be deleted through one's own house.
	if status, _ := a.do(http.MethodDelete, routeURL(coretest.HouseA, "/categories/"+catSuperB), coretest.Alice, nil); status != 404 {
		t.Fatalf("delete B's category via A: %d", status)
	}
	if a.count("expense_categories", dbx.HashExp{"household": coretest.HouseB}) != 2 || a.count("expense_entries", dbx.HashExp{"household": coretest.HouseB}) != 1 {
		t.Fatal("house B data changed")
	}
}

// Report and CSV only include the household of the route.
func TestExpensesReportAndCSVOnlyOwnHouse(t *testing.T) {
	w := expensesWorld(t, true)
	a := newAPI(t, w)

	status, body := a.do(http.MethodGet, routeURL(coretest.HouseA, "/report?month=2026-11"), coretest.Alice, nil)
	if status != 200 || strings.Contains(body, catSuperB) || strings.Contains(body, coretest.Bob) || !strings.Contains(body, `"total":5720`) {
		t.Fatalf("report A: %d %s", status, body)
	}
	status, body = a.do(http.MethodGet, routeURL(coretest.HouseA, "/report?year=2026"), coretest.Alice, nil)
	if status != 200 || !strings.Contains(body, `"total":6025`) {
		t.Fatalf("year report A: %d %s", status, body)
	}
	status, body = a.do(http.MethodGet, routeURL(coretest.HouseA, "/export.csv?year=2026"), coretest.Alice, nil)
	if status != 200 || strings.Contains(body, "Secreto de B") || !strings.Contains(body, "Mercadona") {
		t.Fatalf("csv A: %d %s", status, body)
	}
	status, body = a.do(http.MethodGet, routeURL(coretest.HouseB, "/report?month=2026-11"), coretest.Bob, nil)
	if status != 200 || strings.Contains(body, catSuperA) || !strings.Contains(body, `"total":99999`) {
		t.Fatalf("report B: %d %s", status, body)
	}
	status, body = a.do(http.MethodGet, routeURL(coretest.HouseB, "/export.csv?month=2026-11"), coretest.Bob, nil)
	if status != 200 || strings.Contains(body, "Mercadona") || !strings.Contains(body, "Secreto de B") {
		t.Fatalf("csv B: %d %s", status, body)
	}
}
