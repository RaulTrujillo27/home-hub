package shopping_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"

	"github.com/raultrujillo27/home-hub/server/internal/core/coretest"
	"github.com/raultrujillo27/home-hub/server/internal/modules/shopping"
)

func TestShoppingModule(t *testing.T) {
	m := shopping.Module{}
	if m.ID() != "shopping" || len(m.Dependencies()) != 0 {
		t.Fatalf("shopping module = %q %v", m.ID(), m.Dependencies())
	}
	if len(shopping.Categories) != 10 || shopping.Categories[len(shopping.Categories)-1] != "other" {
		t.Fatalf("categories = %v", shopping.Categories)
	}
}

func defaultLists(a *api, house string) []*core.Record {
	a.t.Helper()
	rows, err := a.app.FindAllRecords("shopping_lists", dbx.HashExp{"household": house, "is_default": true})
	if err != nil {
		a.t.Fatal(err)
	}
	return rows
}

// The default list "Súper" exists exactly once per house: created when the
// module is enabled, and lazily on first use if it is missing.
func TestDefaultListIsIdempotent(t *testing.T) {
	w := shoppingWorld(t, true)
	a := newAPI(t, w)
	carol := coretest.Carol
	modURL := "/api/hub/households/" + coretest.HouseC + "/modules/shopping"

	for i, on := range []bool{true, true, false, true} {
		if status, body := a.do(http.MethodPut, modURL, carol, map[string]any{"enabled": on}); status != 200 {
			t.Fatalf("toggle %d: %d %s", i, status, body)
		}
	}
	lists := defaultLists(a, coretest.HouseC)
	if len(lists) != 1 || lists[0].GetString("name") != "Súper" {
		t.Fatalf("default lists in C = %d, want one named Súper", len(lists))
	}

	// House B was seeded without hooks: remove its default and let the first
	// sync recreate it.
	if err := a.app.Delete(defaultLists(a, coretest.HouseB)[0]); err != nil {
		t.Fatal(err)
	}
	res := a.sync(coretest.HouseB, coretest.Bob,
		createOp("op-lazy-00001", "itemlazy0000001", map[string]any{"name": "Leche"}),
		createOp("op-lazy-00002", "itemlazy0000002", map[string]any{"name": "Pan"}))
	wantStatus(t, "lazy create 1", res[0], "applied")
	wantStatus(t, "lazy create 2", res[1], "applied")
	lists = defaultLists(a, coretest.HouseB)
	if len(lists) != 1 {
		t.Fatalf("default lists in B = %d, want 1", len(lists))
	}
	for _, id := range []string{"itemlazy0000001", "itemlazy0000002"} {
		if got := a.item(id).GetString("list"); got != lists[0].Id {
			t.Fatalf("item %s list = %q, want default %q", id, got, lists[0].Id)
		}
	}
}

// D3: "Súper" can be renamed but not deleted; extra lists can be created,
// renamed and deleted (with their items); is_default is backend-only. D4: any
// member can do all of it.
func TestListRules(t *testing.T) {
	w := shoppingWorld(t, true)
	a := newAPI(t, w)
	carol := coretest.Carol

	if status, body := a.do(http.MethodPatch, listsURL+"/"+listSuperA, carol, map[string]any{"name": "Mercadona"}); status != 200 || !strings.Contains(body, `"name":"Mercadona"`) {
		t.Fatalf("rename default: %d %s", status, body)
	}
	if status, _ := a.do(http.MethodDelete, listsURL+"/"+listSuperA, carol, nil); status != 404 {
		t.Fatalf("delete default: %d", status)
	}
	if status, _ := a.do(http.MethodPatch, listsURL+"/"+listSuperA, carol, map[string]any{"is_default": false}); status != 404 {
		t.Fatalf("unset default: %d", status)
	}
	if status, _ := a.do(http.MethodPatch, listsURL+"/"+listFarmA, carol, map[string]any{"is_default": true}); status != 404 {
		t.Fatalf("set default: %d", status)
	}
	if status, _ := a.do(http.MethodPost, listsURL, carol, map[string]any{"household": coretest.HouseA, "name": "Otra", "is_default": true}); status != 400 {
		t.Fatalf("create default: %d", status)
	}
	if status, _ := a.do(http.MethodPost, listsURL, carol, map[string]any{"household": coretest.HouseA, "name": "   "}); status != 400 {
		t.Fatalf("blank name: %d", status)
	}
	if status, _ := a.do(http.MethodPost, listsURL, carol, map[string]any{"household": coretest.HouseA, "name": strings.Repeat("a", 61)}); status != 400 {
		t.Fatalf("long name: %d", status)
	}
	// Carol is also owner of C (enable it so the move target is valid).
	if status, _ := a.do(http.MethodPut, "/api/hub/households/"+coretest.HouseC+"/modules/shopping", carol, map[string]any{"enabled": true}); status != 200 {
		t.Fatal("enable C")
	}
	if status, _ := a.do(http.MethodPatch, listsURL+"/"+listFarmA, carol, map[string]any{"household": coretest.HouseC}); status != 404 {
		t.Fatalf("move list to own other house: %d", status)
	}

	status, body := a.do(http.MethodPost, listsURL, carol, map[string]any{"household": coretest.HouseA, "name": "Bricolaje", "position": 2})
	if status != 200 {
		t.Fatalf("create list: %d %s", status, body)
	}
	if n := a.count("activity", dbx.HashExp{"household": coretest.HouseA, "module_id": "shopping", "action": "list_created", "actor": carol}); n != 1 {
		t.Fatalf("list_created events = %d, want 1", n)
	}

	// Deleting a list deletes its items (pills) and leaves the rest.
	if status, _ := a.do(http.MethodDelete, listsURL+"/"+listFarmA, carol, nil); status != 204 {
		t.Fatalf("delete extra list: %d", status)
	}
	if a.item(itemPillsA) != nil || a.item(itemMilkA) == nil {
		t.Fatal("cascade deleted the wrong items")
	}
	ev, err := a.app.FindFirstRecordByFilter("activity", "household = {:h} && action = 'list_deleted'", dbx.Params{"h": coretest.HouseA})
	if err != nil || ev.GetString("actor") != carol || ev.GetString("summary") != "Ha borrado la lista «Farmacia»" {
		t.Fatalf("list_deleted event: %v %v", err, ev)
	}
}

// An item can never point to a list of another house: not on create, not on
// move (sync), not even through a direct backend save.
func TestItemListSameHousehold(t *testing.T) {
	w := shoppingWorld(t, true)
	a := newAPI(t, w)

	res := a.sync(coretest.HouseA, coretest.Alice,
		createOp("op-cross-0001", "itemcross000001", map[string]any{"name": "Leche", "list": listSuperB}),
		updateOp("op-cross-0002", itemBreadA, 1, map[string]any{"list": listSuperB}),
		updateOp("op-cross-0003", itemBreadA, 1, map[string]any{"household": coretest.HouseB}),
		updateOp("op-cross-0004", itemBreadA, 1, map[string]any{"list": listFarmA}),
	)
	wantStatus(t, "create with foreign list", res[0], "rejected")
	if res[0].Reason != "Esa lista no existe en esta casa." {
		t.Fatalf("reason = %q", res[0].Reason)
	}
	wantStatus(t, "move to foreign list", res[1], "rejected")
	wantStatus(t, "change household", res[2], "rejected")
	wantStatus(t, "move within the house", res[3], "applied")
	if a.item("itemcross000001") != nil {
		t.Fatal("item created with a foreign list")
	}
	bread := a.item(itemBreadA)
	if bread.GetString("household") != coretest.HouseA || bread.GetString("list") != listFarmA {
		t.Fatalf("bread = %v", bread.FieldsData())
	}

	// Backend safety net (model hook).
	bread.Set("list", listSuperB)
	if err := a.app.Save(bread); err == nil {
		t.Fatal("direct save with a foreign list succeeded")
	}
	bread = a.item(itemBreadA)
	bread.Set("household", coretest.HouseB)
	bread.Set("list", listSuperB)
	if err := a.app.Save(bread); err == nil {
		t.Fatal("direct move to another house succeeded")
	}
	bread = a.item(itemBreadA)
	bread.Set("source", "recipe")
	if err := a.app.Save(bread); err == nil {
		t.Fatal("source changed")
	}
}
