package expenses_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/pocketbase/dbx"

	"github.com/raultrujillo27/home-hub/server/internal/core/coretest"
	"github.com/raultrujillo27/home-hub/server/internal/modules/expenses"
)

// Enabling the module seeds the default categories in the same transaction;
// disabling and re-enabling never duplicates them.
func TestDefaultCategoriesOnEnable(t *testing.T) {
	w := expensesWorld(t, true)
	a := newAPI(t, w)
	toggle := func(on bool) {
		t.Helper()
		status, body := a.do(http.MethodPut, "/api/hub/households/"+coretest.HouseC+"/modules/expenses", coretest.Carol, map[string]any{"enabled": on})
		if status != 200 {
			t.Fatalf("toggle %v: %d %s", on, status, body)
		}
	}
	toggle(true)
	cats, err := a.app.FindAllRecords("expense_categories", dbx.HashExp{"household": coretest.HouseC})
	if err != nil {
		t.Fatal(err)
	}
	if len(cats) != len(expenses.DefaultCategories) {
		t.Fatalf("categories = %d, want %d", len(cats), len(expenses.DefaultCategories))
	}
	byName := map[string]bool{}
	defaults := 0
	for _, c := range cats {
		byName[c.GetString("name")] = true
		if c.GetBool("is_default") {
			defaults++
			if c.GetString("name") != "Otros" {
				t.Fatalf("default category is %q, want Otros", c.GetString("name"))
			}
		}
		if c.GetString("icon") == "" {
			t.Fatalf("category %q has no icon", c.GetString("name"))
		}
	}
	for _, name := range []string{"Supermercado", "Vivienda", "Suministros", "Transporte", "Restaurantes", "Ocio", "Salud", "Ropa", "Regalos", "Otros"} {
		if !byName[name] {
			t.Fatalf("missing default category %q", name)
		}
	}
	if defaults != 1 {
		t.Fatalf("default categories = %d, want 1", defaults)
	}

	toggle(false)
	toggle(true)
	toggle(true)
	if n := a.count("expense_categories", dbx.HashExp{"household": coretest.HouseC}); n != len(expenses.DefaultCategories) {
		t.Fatalf("categories after re-enable = %d, want %d", n, len(expenses.DefaultCategories))
	}
}

// If "Otros" were missing (e.g. data restored by hand), the first use of the
// module routes creates it again, without touching the other categories.
func TestDefaultCategoryOnFirstUse(t *testing.T) {
	w := expensesWorld(t, true)
	a := newAPI(t, w)
	r := a.record("expense_categories", catOtrosB)
	if err := a.app.Delete(r); err != nil {
		t.Fatal(err)
	}
	if status, body := a.do(http.MethodGet, routeURL(coretest.HouseB, "/report"), coretest.Bob, nil); status != 200 {
		t.Fatalf("report: %d %s", status, body)
	}
	if n := a.count("expense_categories", dbx.HashExp{"household": coretest.HouseB, "is_default": true, "name": "Otros"}); n != 1 {
		t.Fatalf("Otros in B = %d, want 1", n)
	}
	if n := a.count("expense_categories", dbx.HashExp{"household": coretest.HouseB}); n != 2 {
		t.Fatalf("categories in B = %d, want 2", n)
	}
}

func TestCategoryValidation(t *testing.T) {
	w := expensesWorld(t, true)
	a := newAPI(t, w)
	cases := []struct {
		name   string
		body   map[string]any
		status int
		msg    string
	}{
		{"empty", map[string]any{"name": "  "}, 400, "El nombre de la categoría es obligatorio"},
		{"too long", map[string]any{"name": strings.Repeat("a", 41)}, 400, "El nombre de la categoría no puede superar 40 caracteres"},
		{"duplicate any case", map[string]any{"name": " supermercado "}, 400, "Ya existe una categoría con ese nombre"},
		{"duplicate upper case", map[string]any{"name": "OCIO"}, 400, "Ya existe una categoría con ese nombre"},
		{"negative order", map[string]any{"name": "Orden", "order": -1}, 400, "El orden de la categoría no es válido"},
		{"decimal order", map[string]any{"name": "Orden", "order": 1.5}, 400, "El orden de la categoría no es válido"},
		{"same name as in B is fine", map[string]any{"name": "Mascotas"}, 200, `"name":"Mascotas"`},
		{"client cannot create a default", map[string]any{"name": "Fijo", "is_default": true}, 400, `"data":{}`},
	}
	for _, c := range cases {
		c.body["household"] = coretest.HouseA
		status, out := a.do(http.MethodPost, categoriesURL, coretest.Alice, c.body)
		if status != c.status || !strings.Contains(out, c.msg) {
			t.Errorf("%s: %d %s, want %d %q", c.name, status, out, c.status, c.msg)
		}
	}
	// Accented names compare without case too.
	if status, out := a.do(http.MethodPost, categoriesURL, coretest.Alice, map[string]any{"household": coretest.HouseA, "name": "Óptica"}); status != 200 {
		t.Fatalf("create Óptica: %d %s", status, out)
	}
	if status, out := a.do(http.MethodPost, categoriesURL, coretest.Alice, map[string]any{"household": coretest.HouseA, "name": "óptica"}); status != 400 || !strings.Contains(out, "Ya existe una categoría con ese nombre") {
		t.Fatalf("create óptica: %d %s", status, out)
	}
	// Rename to its own name in another case is fine; to another's is not.
	if status, out := a.do(http.MethodPatch, categoriesURL+"/"+catOcioA, coretest.Carol, map[string]any{"name": "ocio", "icon": "🎬", "order": 3}); status != 200 {
		t.Fatalf("rename own case: %d %s", status, out)
	}
	if status, out := a.do(http.MethodPatch, categoriesURL+"/"+catOcioA, coretest.Carol, map[string]any{"name": "Supermercado"}); status != 400 || !strings.Contains(out, "Ya existe una categoría con ese nombre") {
		t.Fatalf("rename to existing: %d %s", status, out)
	}
	// is_default never changes through the API.
	if status, _ := a.do(http.MethodPatch, categoriesURL+"/"+catOtrosA, coretest.Alice, map[string]any{"is_default": false}); status != 404 {
		t.Fatalf("unset default: %d", status)
	}
	if status, _ := a.do(http.MethodPatch, categoriesURL+"/"+catOcioA, coretest.Alice, map[string]any{"is_default": true}); status != 404 {
		t.Fatalf("set default: %d", status)
	}
	// "Otros" can be renamed but not deleted.
	if status, out := a.do(http.MethodPatch, categoriesURL+"/"+catOtrosA, coretest.Alice, map[string]any{"name": "Varios"}); status != 200 {
		t.Fatalf("rename Otros: %d %s", status, out)
	}
	if status, _ := a.do(http.MethodDelete, categoriesURL+"/"+catOtrosA, coretest.Alice, nil); status != 404 {
		t.Fatalf("delete default via records API: %d", status)
	}
}

// Deleting a category with entries through the records API is refused; the
// module route moves them (to "Otros" by default) and deletes it at once.
func TestDeleteCategory(t *testing.T) {
	w := expensesWorld(t, true)
	a := newAPI(t, w)

	status, out := a.do(http.MethodDelete, categoriesURL+"/"+catSuperA, coretest.Alice, nil)
	if status != 400 || !strings.Contains(out, "La categoría tiene gastos") {
		t.Fatalf("direct delete with entries: %d %s", status, out)
	}
	if a.record("expense_categories", catSuperA) == nil {
		t.Fatal("category deleted")
	}

	// Default target: "Otros".
	status, out = a.do(http.MethodDelete, routeURL(coretest.HouseA, "/categories/"+catSuperA), coretest.Carol, nil)
	if status != 200 || !strings.Contains(out, `"moved":2`) {
		t.Fatalf("delete Supermercado: %d %s", status, out)
	}
	if a.record("expense_categories", catSuperA) != nil {
		t.Fatal("Supermercado still exists")
	}
	for _, id := range []string{entryA1, entryA3} {
		r := a.record("expense_entries", id)
		if r == nil || r.GetString("category") != catOtrosA {
			t.Fatalf("entry %s not moved to Otros", id)
		}
	}
	if n := a.count("expense_entries", dbx.HashExp{"household": coretest.HouseA}); n != 3 {
		t.Fatalf("entries in A = %d, want 3", n)
	}

	// Explicit target.
	status, out = a.do(http.MethodDelete, routeURL(coretest.HouseA, "/categories/"+catOcioA+"?moveTo="+catOtrosA), coretest.Alice, nil)
	if status != 200 || !strings.Contains(out, `"moved":1`) {
		t.Fatalf("delete Ocio: %d %s", status, out)
	}
	if r := a.record("expense_entries", entryA2); r.GetString("category") != catOtrosA {
		t.Fatal("entry A2 not moved")
	}

	// Without entries, the records API delete works.
	status, out = a.do(http.MethodPost, categoriesURL, coretest.Alice, map[string]any{"household": coretest.HouseA, "name": "Vacía"})
	if status != 200 {
		t.Fatalf("create: %d %s", status, out)
	}
	var created struct{ ID string }
	a.mustJSON(out, &created)
	if status, out := a.do(http.MethodDelete, categoriesURL+"/"+created.ID, coretest.Alice, nil); status != 204 {
		t.Fatalf("direct delete without entries: %d %s", status, out)
	}
}

func TestDeleteCategoryErrors(t *testing.T) {
	w := expensesWorld(t, true)
	a := newAPI(t, w)
	cases := []struct {
		name   string
		url    string
		status int
		msg    string
	}{
		{"default", "/categories/" + catOtrosA, 400, "La categoría «Otros» no se puede borrar"},
		{"missing", "/categories/catmissing00000", 404, "La categoría no existe"},
		{"other house", "/categories/" + catSuperB, 404, "La categoría no existe"},
		{"target is itself", "/categories/" + catOcioA + "?moveTo=" + catOcioA, 400, "Elige otra categoría a la que mover los gastos"},
		{"target of another house", "/categories/" + catOcioA + "?moveTo=" + catSuperB, 400, "La categoría de destino no existe"},
		{"target missing", "/categories/" + catOcioA + "?moveTo=catmissing00000", 400, "La categoría de destino no existe"},
	}
	for _, c := range cases {
		status, out := a.do(http.MethodDelete, routeURL(coretest.HouseA, c.url), coretest.Alice, nil)
		if status != c.status || !strings.Contains(out, c.msg) {
			t.Errorf("%s: %d %s, want %d %q", c.name, status, out, c.status, c.msg)
		}
	}
	if a.count("expense_categories", dbx.HashExp{"household": coretest.HouseA}) != 3 || a.record("expense_entries", entryA2).GetString("category") != catOcioA {
		t.Fatal("data changed")
	}
}

// Deleting a household deletes its categories and entries (cascade), even
// though entries require their category; other houses keep theirs.
func TestHouseholdDeletionCascades(t *testing.T) {
	w := expensesWorld(t, true)
	a := newAPI(t, w)
	h, err := a.app.FindRecordById("households", coretest.HouseA)
	if err != nil {
		t.Fatal(err)
	}
	if err := a.app.Delete(h); err != nil {
		t.Fatalf("delete household: %v", err)
	}
	if a.count("expense_entries", dbx.HashExp{"household": coretest.HouseA}) != 0 || a.count("expense_categories", dbx.HashExp{"household": coretest.HouseA}) != 0 {
		t.Fatal("house A data left behind")
	}
	if a.count("expense_entries", nil) != 1 || a.count("expense_categories", nil) != 2 {
		t.Fatal("house B data changed")
	}
}
