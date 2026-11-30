package meals_test

import (
	"net/http"
	"strconv"
	"strings"
	"testing"

	"github.com/pocketbase/dbx"

	"github.com/raultrujillo27/home-hub/server/internal/core/coretest"
)

type previewLine struct {
	Key      string   `json:"key"`
	Name     string   `json:"name"`
	Quantity *float64 `json:"quantity"`
	Unit     string   `json:"unit"`
	Note     string   `json:"note"`
	Recipes  []string `json:"recipes"`
	InList   bool     `json:"in_list"`
}

type previewList struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	IsDefault bool   `json:"is_default"`
}

type preview struct {
	From     string        `json:"from"`
	To       string        `json:"to"`
	List     *previewList  `json:"list"`
	Lists    []previewList `json:"lists"`
	Items    []previewLine `json:"items"`
	MaxItems int           `json:"max_items"`
}

// weekWorld plans the week of 30 November in A (and something in B):
//   - Mon lunch: Lentejas for 4 (its servings);
//   - Tue dinner: Cocido for 4 (twice its 2 servings);
//   - Wed lunch: "Sobras" (free text, adds nothing);
//   - Mon 7 December (next week): Lentejas, outside the range;
//   - B: its secret recipe on Monday.
func weekWorld(t *testing.T) *api {
	w := mealsWorld(t, true)
	a := newAPI(t, w)
	a.entry("entrymon0000000", coretest.HouseA, "2026-11-30", "lunch", 0, recipeLentejasA, "", 4)
	a.entry("entrytue0000000", coretest.HouseA, "2026-12-01", "dinner", 0, recipeCocidoA, "", 4)
	a.entry("entrywed0000000", coretest.HouseA, "2026-12-02", "lunch", 0, "", "Sobras", 0)
	a.entry("entrynext000000", coretest.HouseA, "2026-12-07", "lunch", 0, recipeLentejasA, "", 4)
	a.entry("entryb000000000", coretest.HouseB, "2026-11-30", "lunch", 0, recipeB, "", 4)
	return a
}

func (a *api) preview(user, query string) preview {
	a.t.Helper()
	status, body := a.do(http.MethodGet, routeURL(coretest.HouseA, "/shopping-preview"+query), user, nil)
	if status != 200 {
		a.t.Fatalf("preview %s: %d %s", query, status, body)
	}
	if strings.Contains(body, "ecreto") {
		a.t.Fatalf("preview leaks B: %s", body)
	}
	var p preview
	a.mustJSON(body, &p)
	return p
}

func lineString(l previewLine) string {
	q := "-"
	if l.Quantity != nil {
		q = strconv.FormatFloat(*l.Quantity, 'f', -1, 64)
	}
	s := l.Name + " " + q + " " + l.Unit + " (" + l.Note + ")"
	if l.InList {
		s += " [ya en la lista]"
	}
	return s
}

// D3/D4: scaled and aggregated ingredients of the range, with the pending
// items of the default list marked "Ya en la lista".
func TestShoppingPreview(t *testing.T) {
	a := weekWorld(t)
	p := a.preview(coretest.Carol, "?from=2026-11-30&to=2026-12-06")
	if p.From != "2026-11-30" || p.To != "2026-12-06" || p.MaxItems != 100 {
		t.Fatalf("preview header = %+v", p)
	}
	if p.List == nil || p.List.ID != listSuperA || p.List.Name != "Súper" || len(p.Lists) != 2 || !p.Lists[0].IsDefault || p.Lists[1].ID != listFarmA {
		t.Fatalf("lists = %+v / %+v", p.List, p.Lists)
	}
	var got []string
	for _, l := range p.Items {
		got = append(got, lineString(l))
	}
	want := []string{
		"cebolla 2  (Para: Lentejas, Cocido) [ya en la lista]", // 1 + ½ × 2
		"garbanzos 400 g (Para: Cocido)",                       // 200 × 2
		"lentejas 300 g (Para: Lentejas)",
		"sal -  (Para: Lentejas, Cocido)",
		"zanahorias 2  (Para: Lentejas)",
	}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("items:\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if r := p.Items[0].Recipes; len(r) != 2 || r[0] != recipeLentejasA || r[1] != recipeCocidoA {
		t.Fatalf("recipes = %v", r)
	}

	// Another list of the house: nothing pending there.
	p = a.preview(coretest.Alice, "?from=2026-11-30&to=2026-12-06&list="+listFarmA)
	if p.List == nil || p.List.ID != listFarmA || p.Items[0].InList {
		t.Fatalf("Farmacia preview = %+v %+v", p.List, p.Items[0])
	}
	// One day: only Monday's Lentejas.
	p = a.preview(coretest.Alice, "?from=2026-11-30&to=2026-11-30")
	if len(p.Items) != 4 || p.Items[0].Name != "cebolla" || *p.Items[0].Quantity != 1 {
		t.Fatalf("one day = %+v", p.Items)
	}
	// Free text only: nothing to buy.
	p = a.preview(coretest.Alice, "?from=2026-12-02&to=2026-12-02")
	if p.Items == nil || len(p.Items) != 0 {
		t.Fatalf("free text day = %#v", p.Items)
	}
	// Without dates: the current week (never fails).
	a.preview(coretest.Alice, "")
}

func TestShoppingPreviewErrors(t *testing.T) {
	a := weekWorld(t)
	for query, msg := range map[string]string{
		"?from=2026-11-30&to=2026-12-14":                    "El periodo debe ser de 1 a 14 días.",
		"?from=2026-11-30&to=2026-11-29":                    "El periodo debe ser de 1 a 14 días.",
		"?from=30-11-2026&to=2026-12-06":                    "El periodo no es válido.",
		"?from=2026-11-30&to=x":                             "El periodo no es válido.",
		"?from=2026-11-30&to=2026-12-06&list=" + listSuperB: "Esa lista no existe en esta casa.",
	} {
		status, body := a.do(http.MethodGet, routeURL(coretest.HouseA, "/shopping-preview"+query), coretest.Alice, nil)
		if status != 400 || !strings.Contains(body, msg) {
			t.Errorf("%s: %d %s, want 400 %q", query, status, body, msg)
		}
	}
	// 14 days is fine.
	a.preview(coretest.Alice, "?from=2026-11-30&to=2026-12-13")
}

// Only what the user sends (the checked lines) goes to the list, through
// shopping.Service.
func TestSendToShopping(t *testing.T) {
	a := weekWorld(t)
	status, body := a.do(http.MethodPost, routeURL(coretest.HouseA, "/send-to-shopping"), coretest.Carol, map[string]any{
		"list": listFarmA,
		"items": []map[string]any{
			{"name": "garbanzos", "quantity": 400, "unit": "g", "note": "Para: Cocido"},
			{"name": "sal", "quantity": nil, "unit": "", "note": "Para: Lentejas, Cocido"},
		},
	})
	if status != 200 || !contains(body, `"added":2`, `"id":"`+listFarmA+`"`, `"name":"Farmacia"`) {
		t.Fatalf("send: %d %s", status, body)
	}
	items, err := a.app.FindRecordsByFilter("shopping_items", "list = {:l}", "name", 0, 0, dbx.Params{"l": listFarmA})
	if err != nil || len(items) != 2 {
		t.Fatalf("Farmacia items: %v %v", items, err)
	}
	if g := items[0]; g.GetString("name") != "garbanzos" || g.GetFloat("quantity") != 400 || g.GetString("unit") != "g" ||
		g.GetString("note") != "Para: Cocido" || g.GetString("source") != "recipe" || g.GetString("added_by") != coretest.Carol || g.GetString("household") != coretest.HouseA {
		t.Fatalf("garbanzos = %v", g)
	}
	if s := items[1]; s.GetString("name") != "sal" || s.GetFloat("quantity") != 0 {
		t.Fatalf("sal = %v", s)
	}
	// Default list when none is given.
	status, body = a.do(http.MethodPost, routeURL(coretest.HouseA, "/send-to-shopping"), coretest.Alice, map[string]any{
		"items": []map[string]any{{"name": "lentejas", "quantity": 300, "unit": "g"}},
	})
	if status != 200 || !contains(body, `"added":1`, `"name":"Súper"`) {
		t.Fatalf("send to default: %d %s", status, body)
	}
	// Once sent, the preview marks it as already in the list.
	p := a.preview(coretest.Alice, "?from=2026-11-30&to=2026-12-06")
	for _, l := range p.Items {
		if l.Name == "lentejas" && !l.InList {
			t.Fatal("sent item must be marked as already in the list")
		}
	}
}

func TestSendToShoppingErrors(t *testing.T) {
	a := weekWorld(t)
	before := a.count("shopping_items", nil)
	many := make([]map[string]any, 101)
	for i := range many {
		many[i] = map[string]any{"name": "cosa"}
	}
	for _, c := range []struct {
		name string
		body any
		msg  string
	}{
		{"no items", map[string]any{"items": []any{}}, "No hay productos que añadir."},
		{"too many", map[string]any{"items": many}, "Se pueden mandar como máximo 100 productos a la vez; acorta el periodo."},
		{"list of another house", map[string]any{"list": listSuperB, "items": []map[string]any{{"name": "sal"}}}, "Esa lista no existe en esta casa."},
		{"invalid item", map[string]any{"items": []map[string]any{{"name": "sal"}, {"name": " "}}}, "Producto 2: El nombre es obligatorio."},
		{"bad quantity", map[string]any{"items": []map[string]any{{"name": "sal", "quantity": -2}}}, "La cantidad debe estar entre 0 y 99999."},
		{"bad body", "no es json", "La petición no es válida."},
	} {
		status, body := a.do(http.MethodPost, routeURL(coretest.HouseA, "/send-to-shopping"), coretest.Alice, c.body)
		if status != 400 || !strings.Contains(body, c.msg) {
			t.Errorf("%s: %d %s, want 400 %q", c.name, status, body, c.msg)
		}
	}
	if a.count("shopping_items", nil) != before {
		t.Fatal("failed sends created items")
	}
}
