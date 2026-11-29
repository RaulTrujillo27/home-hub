package shopping_test

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/tools/router"

	"github.com/raultrujillo27/home-hub/server/internal/core/coretest"
	"github.com/raultrujillo27/home-hub/server/internal/modules/shopping"
)

func TestClearChecked(t *testing.T) {
	w := shoppingWorld(t, true)
	a := newAPI(t, w)
	carol := coretest.Carol

	status, body := a.do(http.MethodPost, routeURL(coretest.HouseA, "/lists/"+listSuperA+"/clear-checked"), carol, nil)
	if status != 200 || !strings.Contains(body, `"deleted":1`) {
		t.Fatalf("clear: %d %s", status, body)
	}
	if a.item(itemMilkA) != nil {
		t.Fatal("checked milk still there")
	}
	if a.item(itemBreadA) == nil || a.item(itemPillsA) == nil || a.item(itemB) == nil {
		t.Fatal("clear removed items it should keep (unchecked, other list or other house)")
	}
	ev, err := a.app.FindFirstRecordByFilter("activity", "household = {:h} && action = 'checked_cleared'", dbx.Params{"h": coretest.HouseA})
	if err != nil || ev.GetString("actor") != carol || ev.GetString("module_id") != "shopping" || ev.GetString("summary") != "Ha vaciado los marcados de «Súper» (1 producto)" {
		t.Fatalf("checked_cleared event: %v %v", err, ev)
	}

	// Nothing left to clear: no event.
	if status, body := a.do(http.MethodPost, routeURL(coretest.HouseA, "/lists/"+listSuperA+"/clear-checked"), carol, nil); status != 200 || !strings.Contains(body, `"deleted":0`) {
		t.Fatalf("second clear: %d %s", status, body)
	}
	if n := a.count("activity", dbx.HashExp{"action": "checked_cleared"}); n != 1 {
		t.Fatalf("checked_cleared events = %d, want 1", n)
	}
	// A list of another house through my house's route.
	if status, body := a.do(http.MethodPost, routeURL(coretest.HouseA, "/lists/"+listSuperB+"/clear-checked"), carol, nil); status != 404 || !strings.Contains(body, "Esa lista no existe en esta casa.") {
		t.Fatalf("foreign list: %d %s", status, body)
	}
	if a.item(itemB) == nil {
		t.Fatal("house B item deleted")
	}
}

type suggestion struct {
	ID       string  `json:"id"`
	Name     string  `json:"name"`
	Category string  `json:"category"`
	Unit     string  `json:"unit"`
	Uses     float64 `json:"uses"`
}

func (a *api) suggestions(house, user, q string) []suggestion {
	a.t.Helper()
	status, body := a.do(http.MethodGet, routeURL(house, "/suggestions?q="+q), user, nil)
	if status != 200 {
		a.t.Fatalf("suggestions: %d %s", status, body)
	}
	var out struct {
		Items []suggestion `json:"items"`
	}
	if err := json.Unmarshal([]byte(body), &out); err != nil {
		a.t.Fatal(err)
	}
	return out.Items
}

// D8: the house remembers what it bought (name, last category and unit),
// sorted by use, only its own history; D2: the category is remembered per
// product.
func TestSuggestions(t *testing.T) {
	w := shoppingWorld(t, true)
	a := newAPI(t, w)

	a.sync(coretest.HouseA, coretest.Alice,
		createOp("op-sug-a-0001", "itemsuga0000001", map[string]any{"name": "Lechuga", "category": "fruit_veg"}),
		createOp("op-sug-a-0002", "itemsuga0000002", map[string]any{"name": "Leche", "category": "dairy_eggs", "unit": "l", "checked": true}),
	)
	// Same product, different spelling and no category: reuses the category.
	res := a.sync(coretest.HouseA, coretest.Carol, createOp("op-sug-c-0001", "itemsugc0000001", map[string]any{"name": " leche "}))
	if res[0].Record["category"] != "dairy_eggs" {
		t.Fatalf("remembered category = %v", res[0].Record["category"])
	}
	a.sync(coretest.HouseB, coretest.Bob, createOp("op-sug-b-0001", "itemsugb0000001", map[string]any{"name": "Lentejas de B"}))

	got := a.suggestions(coretest.HouseA, coretest.Carol, "LE")
	if len(got) != 2 || got[0].Name != "leche" || got[0].Uses != 2 || got[0].Category != "dairy_eggs" || got[0].Unit != "l" || got[1].Name != "Lechuga" {
		t.Fatalf("suggestions A = %+v", got)
	}
	for _, s := range a.suggestions(coretest.HouseA, coretest.Alice, "") {
		if strings.Contains(s.Name, "de B") {
			t.Fatalf("house A sees B's history: %+v", s)
		}
	}
	gotB := a.suggestions(coretest.HouseB, coretest.Bob, "le")
	if len(gotB) != 1 || gotB[0].Name != "Lentejas de B" {
		t.Fatalf("suggestions B = %+v", gotB)
	}

	// Survives clearing the checked items.
	a.do(http.MethodPost, routeURL(coretest.HouseA, "/lists/"+listSuperA+"/clear-checked"), coretest.Alice, nil)
	if len(a.suggestions(coretest.HouseA, coretest.Alice, "leche")) != 1 {
		t.Fatal("suggestion lost after clear-checked")
	}

	// Deleting a suggestion: only from its own house.
	leche := got[0].ID
	if status, _ := a.do(http.MethodDelete, routeURL(coretest.HouseB, "/suggestions/"+leche), coretest.Bob, nil); status != 404 {
		t.Fatalf("delete A's suggestion from B: %d", status)
	}
	if status, _ := a.do(http.MethodDelete, routeURL(coretest.HouseA, "/suggestions/"+leche), coretest.Carol, nil); status != 204 {
		t.Fatalf("delete own suggestion: %d", status)
	}
	if n := a.count("shopping_suggestions", dbx.HashExp{"id": leche}); n != 0 {
		t.Fatal("suggestion not deleted")
	}
	if status, _ := a.do(http.MethodGet, routeURL(coretest.HouseA, "/suggestions?q="+strings.Repeat("a", 101)), coretest.Alice, nil); status != 400 {
		t.Fatalf("long query: %d", status)
	}
}

func TestCategoryOrder(t *testing.T) {
	w := shoppingWorld(t, true)
	a := newAPI(t, w)
	url := routeURL(coretest.HouseA, "/category-order")

	order := append([]string{"other"}, shopping.Categories[:len(shopping.Categories)-1]...)
	if status, body := a.do(http.MethodPut, url, coretest.Carol, map[string]any{"order": order}); status != 200 || !strings.Contains(body, `"order":["other","fruit_veg"`) {
		t.Fatalf("set order: %d %s", status, body)
	}
	if status, _ := a.do(http.MethodPut, url, coretest.Alice, map[string]any{"order": shopping.Categories}); status != 200 {
		t.Fatalf("update order: %d", status)
	}
	if n := a.count("shopping_category_order", dbx.HashExp{"household": coretest.HouseA}); n != 1 {
		t.Fatalf("order rows = %d, want 1", n)
	}
	for name, bad := range map[string][]string{
		"missing":   shopping.Categories[1:],
		"duplicate": append([]string{"bakery"}, shopping.Categories[1:]...),
		"unknown":   append([]string{"jewels"}, shopping.Categories[1:]...),
	} {
		if status, body := a.do(http.MethodPut, url, coretest.Alice, map[string]any{"order": bad}); status != 400 || !strings.Contains(body, "cada categoría una sola vez") {
			t.Fatalf("%s order: %d %s", name, status, body)
		}
	}
	if n := a.count("shopping_category_order", dbx.HashExp{"household": coretest.HouseB}); n != 0 {
		t.Fatal("order leaked to B")
	}
}

func apiStatus(err error) int {
	var apiErr *router.ApiError
	if errors.As(err, &apiErr) {
		return apiErr.Status
	}
	return 0
}

func TestServiceAddItems(t *testing.T) {
	w := shoppingWorld(t, true)
	a := newAPI(t, w)
	svc := shopping.NewService()
	in := shopping.AddItemsInput{
		HouseholdID: coretest.HouseA,
		ActorID:     coretest.Carol,
		SourceRef:   "recipe00000001",
		Items: []shopping.NewItem{
			{Name: "Tomate", Quantity: 4, Unit: "ud", Category: "fruit_veg"},
			{Name: "Arroz", Quantity: 0.5, Unit: "kg"},
		},
	}
	ids, err := svc.AddItems(a.app, in)
	if err != nil || len(ids) != 2 {
		t.Fatalf("AddItems = %v, %v", ids, err)
	}
	for _, id := range ids {
		r := a.item(id)
		if r == nil || r.GetString("household") != coretest.HouseA || r.GetString("list") != listSuperA || r.GetString("source") != "recipe" ||
			r.GetString("source_ref") != "recipe00000001" || r.GetString("added_by") != coretest.Carol || r.GetInt("rev") != 1 {
			t.Fatalf("added item = %v", r)
		}
	}
	ev, err := a.app.FindFirstRecordByFilter("activity", "household = {:h} && action = 'items_added'", dbx.Params{"h": coretest.HouseA})
	if err != nil || ev.GetString("actor") != coretest.Carol || ev.GetString("summary") != "Ha añadido 2 productos a «Súper» desde una receta" {
		t.Fatalf("items_added event: %v %v", err, ev)
	}

	// To an explicit list of the house.
	in.ListID, in.Items = listFarmA, []shopping.NewItem{{Name: "Tiritas"}}
	if ids, err := svc.AddItems(a.app, in); err != nil || a.item(ids[0]).GetString("list") != listFarmA {
		t.Fatalf("AddItems to Farmacia: %v", err)
	}

	before := a.count("shopping_items", nil)
	fail := func(name string, in shopping.AddItemsInput, status int) {
		t.Helper()
		if _, err := svc.AddItems(a.app, in); apiStatus(err) != status {
			t.Fatalf("%s: err = %v, want status %d", name, err, status)
		}
	}
	ok := shopping.AddItemsInput{HouseholdID: coretest.HouseA, ActorID: coretest.Alice, Items: []shopping.NewItem{{Name: "Sal"}}}
	other := ok
	other.ActorID = coretest.Bob
	fail("actor of another house", other, 403)
	foreignList := ok
	foreignList.ListID = listSuperB
	fail("list of another house", foreignList, 400)
	empty := ok
	empty.Items = nil
	fail("no items", empty, 400)
	invalid := ok
	invalid.Items = []shopping.NewItem{{Name: "Sal"}, {Name: " "}}
	fail("invalid item", invalid, 400)
	if a.count("shopping_items", nil) != before {
		t.Fatal("failed AddItems created items")
	}

	// Module disabled in A.
	if status, _ := a.do(http.MethodPut, "/api/hub/households/"+coretest.HouseA+"/modules/shopping", coretest.Alice, map[string]any{"enabled": false}); status != 200 {
		t.Fatal("disable")
	}
	fail("module disabled", ok, 403)
}
