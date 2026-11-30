package meals_test

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/pocketbase/dbx"

	"github.com/raultrujillo27/home-hub/server/internal/core/coretest"
	"github.com/raultrujillo27/home-hub/server/internal/modules/meals"
)

func newRecipe(fields map[string]any) map[string]any {
	data := map[string]any{"household": coretest.HouseA, "title": "Tortilla de patatas", "servings": 4}
	for k, v := range fields {
		data[k] = v
	}
	return data
}

func recipeIngredients(t *testing.T, a *api, id string) []meals.Ingredient {
	t.Helper()
	var out []meals.Ingredient
	if err := json.Unmarshal([]byte(a.record("meals_recipes", id).GetString("ingredients")), &out); err != nil {
		t.Fatal(err)
	}
	return out
}

// The server reads quantity, unit and name from each line (D2), keeps what
// the user corrected by hand, normalizes tags, sets the authorship and
// records "recipe_created" without the title (D13).
func TestRecipeCreate(t *testing.T) {
	w := mealsWorld(t, true)
	a := newAPI(t, w)
	status, body := a.do(http.MethodPost, recipesURL, coretest.Carol, newRecipe(map[string]any{
		"total_minutes": 45,
		"ingredients": []any{
			"4 huevos",
			"  500 g de patatas ",
			"",
			map[string]any{"text": "1 cebolla"},
			map[string]any{"text": "un buen chorro de aceite", "quantity": 100, "unit": "ml", "name": "aceite de oliva"},
		},
		"steps":      []string{" Pelar las patatas. ", "", "Freír."},
		"tags":       []string{" Rápida ", "rápida", "Cena  fácil"},
		"source_url": "https://example.com/tortilla",
		"created_by": coretest.Bob,
		"updated_by": coretest.Bob,
	}))
	if status != 200 {
		t.Fatalf("create: %d %s", status, body)
	}
	var rec struct{ ID string }
	a.mustJSON(body, &rec)
	r := a.record("meals_recipes", rec.ID)
	if r.GetString("created_by") != coretest.Carol || r.GetString("updated_by") != coretest.Carol {
		t.Fatalf("authorship = %s/%s", r.GetString("created_by"), r.GetString("updated_by"))
	}
	got := recipeIngredients(t, a, rec.ID)
	want := []meals.Ingredient{
		{Text: "4 huevos", Quantity: q(4), Name: "huevos"},
		{Text: "500 g de patatas", Quantity: q(500), Unit: "g", Name: "patatas"},
		{Text: "1 cebolla", Quantity: q(1), Name: "cebolla"},
		{Text: "un buen chorro de aceite", Quantity: q(100), Unit: "ml", Name: "aceite de oliva"},
	}
	if len(got) != len(want) {
		t.Fatalf("ingredients = %+v", got)
	}
	for i := range want {
		g, w := got[i], want[i]
		if g.Text != w.Text || g.Unit != w.Unit || g.Name != w.Name || deref(g.Quantity) != deref(w.Quantity) {
			t.Fatalf("ingredient %d = %+v (q %v), want %+v (q %v)", i, g, deref(g.Quantity), w, deref(w.Quantity))
		}
	}
	if s := r.GetString("steps"); s != `["Pelar las patatas.","Freír."]` {
		t.Fatalf("steps = %s", s)
	}
	if s := r.GetString("tags"); s != `["rápida","cena fácil"]` {
		t.Fatalf("tags = %s", s)
	}
	ev, err := a.app.FindFirstRecordByFilter("activity", "household = {:h} && action = 'recipe_created'", dbx.Params{"h": coretest.HouseA})
	if err != nil || ev.GetString("actor") != coretest.Carol || ev.GetString("module_id") != "meals" ||
		ev.GetString("summary") != "Ha añadido una receta" || ev.GetString("ref_id") != rec.ID {
		t.Fatalf("recipe_created event: %v %v", err, ev)
	}
}

// Any member edits anyone's recipe (D6); created_by never changes and
// updated_by is the caller; a line without name is read again.
func TestRecipeUpdateByAnotherMember(t *testing.T) {
	w := mealsWorld(t, true)
	a := newAPI(t, w)
	status, body := a.do(http.MethodPatch, recipesURL+"/"+recipeLentejasA, coretest.Carol, map[string]any{
		"title": "Lentejas con chorizo", "created_by": coretest.Carol, "updated_by": coretest.Alice,
		"ingredients": []any{"1 chorizo", map[string]any{"text": "300 g de lentejas", "quantity": 250, "unit": "g", "name": "lentejas pardinas"}},
	})
	if status != 200 {
		t.Fatalf("update: %d %s", status, body)
	}
	r := a.record("meals_recipes", recipeLentejasA)
	if r.GetString("title") != "Lentejas con chorizo" || r.GetString("created_by") != coretest.Alice || r.GetString("updated_by") != coretest.Carol {
		t.Fatalf("after update: %s %s %s", r.GetString("title"), r.GetString("created_by"), r.GetString("updated_by"))
	}
	got := recipeIngredients(t, a, recipeLentejasA)
	if len(got) != 2 || got[0].Name != "chorizo" || deref(got[0].Quantity) != 1.0 || got[1].Name != "lentejas pardinas" || deref(got[1].Quantity) != 250.0 {
		t.Fatalf("ingredients = %+v", got)
	}
	// Editing does not record activity.
	if n := a.count("activity", dbx.HashExp{"household": coretest.HouseA, "module_id": "meals"}); n != 0 {
		t.Fatalf("activity events = %d", n)
	}
	// household cannot change, not even to a house of the caller.
	if status, _ := a.do(http.MethodPatch, recipesURL+"/"+recipeLentejasA, coretest.Carol, map[string]any{"household": coretest.HouseC}); status != 404 {
		t.Fatalf("move recipe: %d", status)
	}
	// created_by is immutable whatever the path.
	r.Set("created_by", coretest.Carol)
	if err := a.app.Save(r); err == nil {
		t.Fatal("created_by changed")
	}
}

func TestRecipeValidation(t *testing.T) {
	w := mealsWorld(t, true)
	a := newAPI(t, w)
	many := func(n int, s string) []string {
		out := make([]string, n)
		for i := range out {
			out[i] = s
		}
		return out
	}
	cases := []struct {
		name   string
		fields map[string]any
		msg    string
	}{
		{"empty title", map[string]any{"title": "  "}, "El título es obligatorio."},
		{"long title", map[string]any{"title": strings.Repeat("a", 101)}, "El título no puede superar 100 caracteres."},
		{"control chars", map[string]any{"title": "a\x07b"}, "El título no puede contener caracteres de control."},
		{"no servings", map[string]any{"servings": 0}, "Las raciones deben estar entre 1 y 50."},
		{"too many servings", map[string]any{"servings": 51}, "Las raciones deben estar entre 1 y 50."},
		{"fractional servings", map[string]any{"servings": 2.5}, "Las raciones deben estar entre 1 y 50."},
		{"negative time", map[string]any{"total_minutes": -1}, "El tiempo debe estar entre 0 y 1440 minutos."},
		{"long time", map[string]any{"total_minutes": 1441}, "El tiempo debe estar entre 0 y 1440 minutos."},
		{"too many ingredients", map[string]any{"ingredients": many(101, "sal")}, "Una receta puede tener como máximo 100 ingredientes."},
		{"long ingredient", map[string]any{"ingredients": []string{strings.Repeat("a", 201)}}, "Cada ingrediente puede tener como máximo 200 caracteres."},
		{"bad ingredient", map[string]any{"ingredients": []any{42}}, "Los ingredientes no son válidos."},
		{"bad ingredients", map[string]any{"ingredients": map[string]any{"text": "sal"}}, "Los ingredientes no son válidos."},
		{"bad quantity", map[string]any{"ingredients": []any{map[string]any{"text": "sal", "name": "sal", "quantity": -1}}}, "La cantidad debe estar entre 0 y 99999."},
		{"long unit", map[string]any{"ingredients": []any{map[string]any{"text": "sal", "name": "sal", "unit": strings.Repeat("u", 21)}}}, "La unidad no puede superar 20 caracteres."},
		{"too many steps", map[string]any{"steps": many(51, "Cocinar.")}, "Una receta puede tener como máximo 50 pasos."},
		{"long step", map[string]any{"steps": []string{strings.Repeat("a", 2001)}}, "Cada paso puede tener como máximo 2000 caracteres."},
		{"bad steps", map[string]any{"steps": []any{1}}, "Los pasos no son válidos."},
		{"too many tags", map[string]any{"tags": []string{"a1", "a2", "a3", "a4", "a5", "a6", "a7", "a8", "a9", "a10", "a11"}}, "Una receta puede tener como máximo 10 etiquetas."},
		{"long tag", map[string]any{"tags": []string{strings.Repeat("t", 31)}}, "Cada etiqueta puede tener como máximo 30 caracteres."},
		{"javascript url", map[string]any{"source_url": "javascript:alert(1)"}, "La web de origen debe ser una dirección http o https."},
		{"ftp url", map[string]any{"source_url": "ftp://example.com/x"}, "La web de origen debe ser una dirección http o https."},
		{"relative url", map[string]any{"source_url": "/receta"}, "La web de origen debe ser una dirección http o https."},
	}
	before := a.count("meals_recipes", nil)
	// The same hook validates creates and updates. Half the cases go through
	// each path (PocketBase limits record creates to 20 per 5 s per IP).
	for i, c := range cases {
		method, url, body := http.MethodPost, recipesURL, newRecipe(c.fields)
		if i%2 == 1 {
			method, url, body = http.MethodPatch, recipesURL+"/"+recipeLentejasA, c.fields
		}
		status, resp := a.do(method, url, coretest.Alice, body)
		if status != 400 || !strings.Contains(resp, c.msg) {
			t.Errorf("%s %s: %d %s, want 400 %q", method, c.name, status, resp, c.msg)
		}
	}
	if a.count("meals_recipes", nil) != before {
		t.Fatal("invalid recipes were created")
	}
	if r := a.record("meals_recipes", recipeLentejasA); r.GetString("title") != "Lentejas" || r.GetInt("servings") != 4 || r.GetString("source_url") != "" {
		t.Fatalf("invalid updates changed the recipe: %v", r)
	}
	if a.count("activity", dbx.HashExp{"module_id": "meals"}) != 0 {
		t.Fatal("failed creates recorded activity")
	}
	// The limits themselves are fine.
	status, body := a.do(http.MethodPost, recipesURL, coretest.Alice, newRecipe(map[string]any{
		"title": strings.Repeat("a", 100), "servings": 50, "total_minutes": 1440,
		"ingredients": many(100, strings.Repeat("a", 200)), "steps": many(50, strings.Repeat("ñ", 2000)),
		"tags":       []string{"a1", "a2", "a3", "a4", "a5", "a6", "a7", "a8", "a9", strings.Repeat("t", 30)},
		"source_url": "http://example.com/" + strings.Repeat("x", 100),
	}))
	if status != 200 {
		t.Fatalf("recipe at the limits: %d %.300s", status, body)
	}
}

// D14: deleting a recipe used in the menu leaves those dishes as free text
// with its title, in the same transaction; any member may delete it.
func TestDeleteRecipeUsedInMenu(t *testing.T) {
	w := mealsWorld(t, true)
	a := newAPI(t, w)
	a.entry("entrya000000001", coretest.HouseA, "2026-11-30", "lunch", 0, recipeLentejasA, "", 4)
	a.entry("entrya000000002", coretest.HouseA, "2026-12-01", "dinner", 1, recipeLentejasA, "", 6)
	a.entry("entrya000000003", coretest.HouseA, "2026-12-01", "dinner", 0, recipeCocidoA, "", 2)

	if status, body := a.do(http.MethodDelete, recipesURL+"/"+recipeLentejasA, coretest.Carol, nil); status != 204 {
		t.Fatalf("delete: %d %s", status, body)
	}
	if a.record("meals_recipes", recipeLentejasA) != nil {
		t.Fatal("recipe not deleted")
	}
	for _, id := range []string{"entrya000000001", "entrya000000002"} {
		e := a.record("meals_menu_entries", id)
		if e == nil || e.GetString("recipe") != "" || e.GetString("text") != "Lentejas" {
			t.Fatalf("entry %s after delete: %v", id, e)
		}
	}
	if e := a.record("meals_menu_entries", "entrya000000002"); e.GetInt("servings") != 6 || e.GetInt("position") != 1 {
		t.Fatalf("entry kept its servings and position: %v", e)
	}
	if e := a.record("meals_menu_entries", "entrya000000003"); e.GetString("recipe") != recipeCocidoA {
		t.Fatal("other entries must not change")
	}
}

// A long title is cut to the dish text limit.
func TestDeleteRecipeLongTitle(t *testing.T) {
	w := mealsWorld(t, true)
	a := newAPI(t, w)
	long := strings.Repeat("á", 100)
	r := a.record("meals_recipes", recipeCocidoA)
	r.Set("title", long)
	if err := a.app.Save(r); err != nil {
		t.Fatal(err)
	}
	a.entry("entrya000000001", coretest.HouseA, "2026-11-30", "lunch", 0, recipeCocidoA, "", 2)
	if status, body := a.do(http.MethodDelete, recipesURL+"/"+recipeCocidoA, coretest.Alice, nil); status != 204 {
		t.Fatalf("delete: %d %s", status, body)
	}
	if e := a.record("meals_menu_entries", "entrya000000001"); e.GetString("text") != strings.Repeat("á", 60) {
		t.Fatalf("text = %q", e.GetString("text"))
	}
}

func TestTags(t *testing.T) {
	w := mealsWorld(t, true)
	a := newAPI(t, w)
	status, body := a.do(http.MethodGet, routeURL(coretest.HouseA, "/tags"), coretest.Carol, nil)
	if status != 200 || !strings.Contains(body, `"tags":["cuchara","invierno"]`) || strings.Contains(body, "secreta") {
		t.Fatalf("tags A: %d %s", status, body)
	}
	status, body = a.do(http.MethodGet, routeURL(coretest.HouseB, "/tags"), coretest.Bob, nil)
	if status != 200 || !strings.Contains(body, `"tags":["secreta"]`) {
		t.Fatalf("tags B: %d %s", status, body)
	}
}

// A household has at most meals.MaxRecipes recipes; other houses are not
// affected. Tags are read even from recipes without tags (NULL column).
func TestRecipeCapPerHousehold(t *testing.T) {
	w := mealsWorld(t, true)
	a := newAPI(t, w)
	// House A has 2 recipes: fill it up to the cap, without tags.
	if _, err := a.app.DB().NewQuery(`
		WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < {:count})
		INSERT INTO meals_recipes (id, household, title, servings)
		SELECT printf('fill%011d', i), {:h}, 'Relleno', 2 FROM n`).
		Bind(dbx.Params{"count": meals.MaxRecipes - 2, "h": coretest.HouseA}).Execute(); err != nil {
		t.Fatal(err)
	}
	status, body := a.do(http.MethodPost, recipesURL, coretest.Alice, newRecipe(nil))
	if status != 400 || !strings.Contains(body, "Esta casa ya tiene el máximo de 2000 recetas.") {
		t.Fatalf("over the cap: %d %s", status, body)
	}
	if n := a.count("meals_recipes", dbx.HashExp{"household": coretest.HouseA}); n != meals.MaxRecipes {
		t.Fatalf("recipes in A = %d", n)
	}
	if status, body := a.do(http.MethodPost, recipesURL, coretest.Bob, newRecipe(map[string]any{"household": coretest.HouseB})); status != 200 {
		t.Fatalf("B is not capped: %d %s", status, body)
	}
	if status, body := a.do(http.MethodGet, routeURL(coretest.HouseA, "/tags"), coretest.Alice, nil); status != 200 || !strings.Contains(body, `"tags":["cuchara","invierno"]`) {
		t.Fatalf("tags with NULL rows: %d %s", status, body)
	}
}

// JSON fields above their size are refused before being parsed, even if
// they would shrink after normalization.
func TestRecipeJSONSizeBeforeParsing(t *testing.T) {
	w := mealsWorld(t, true)
	a := newAPI(t, w)
	padded := "a" + strings.Repeat(" ", 4100) + "b"
	status, body := a.do(http.MethodPost, recipesURL, coretest.Alice, newRecipe(map[string]any{"tags": []string{padded}}))
	if status != 400 || !strings.Contains(body, "Las etiquetas no son válidas.") {
		t.Fatalf("oversized tags: %d %.300s", status, body)
	}
}
