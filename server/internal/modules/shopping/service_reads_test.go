package shopping_test

import (
	"net/http"
	"testing"

	"github.com/raultrujillo27/home-hub/server/internal/core/coretest"
	"github.com/raultrujillo27/home-hub/server/internal/modules/shopping"
)

// Lists returns the household's lists (default first by position), only to a
// member with the module enabled (D5 in #9).
func TestServiceLists(t *testing.T) {
	w := shoppingWorld(t, true)
	a := newAPI(t, w)
	svc := shopping.NewService()

	lists, err := svc.Lists(a.app, coretest.HouseA, coretest.Carol)
	if err != nil {
		t.Fatalf("Lists: %v", err)
	}
	want := []shopping.List{
		{ID: listSuperA, Name: "Súper", IsDefault: true},
		{ID: listFarmA, Name: "Farmacia"},
	}
	if len(lists) != len(want) {
		t.Fatalf("Lists = %+v, want %+v", lists, want)
	}
	for i := range want {
		if lists[i] != want[i] {
			t.Fatalf("Lists[%d] = %+v, want %+v", i, lists[i], want[i])
		}
	}

	// House C has shopping disabled (no row): no lists, and no access.
	fail := func(name, house, actor string, status int) {
		t.Helper()
		if _, err := svc.Lists(a.app, house, actor); apiStatus(err) != status {
			t.Fatalf("%s: err = %v, want status %d", name, err, status)
		}
	}
	fail("actor of another house", coretest.HouseA, coretest.Bob, 403)
	fail("trap user on B", coretest.HouseB, coretest.Carol, 403)
	fail("module disabled in C", coretest.HouseC, coretest.Carol, 403)
	fail("unknown actor", coretest.HouseA, "nouser000000000", 403)
	fail("platform admin without membership", coretest.HouseA, coretest.Admin, 403)

	if status, _ := a.do(http.MethodPut, "/api/hub/households/"+coretest.HouseA+"/modules/shopping", coretest.Alice, map[string]any{"enabled": false}); status != 200 {
		t.Fatal("disable")
	}
	fail("module disabled in A", coretest.HouseA, coretest.Alice, 403)
}

// PendingItems returns the unchecked items of a list of the household ("" =
// the default list), with the same authorization as AddItems.
func TestServicePendingItems(t *testing.T) {
	w := shoppingWorld(t, true)
	a := newAPI(t, w)
	svc := shopping.NewService()

	items, err := svc.PendingItems(a.app, coretest.HouseA, "", coretest.Alice)
	if err != nil {
		t.Fatalf("PendingItems default: %v", err)
	}
	// Súper A has milk (checked) and bread (pending).
	if len(items) != 1 || items[0].ID != itemBreadA || items[0].Name != "Pan" {
		t.Fatalf("PendingItems default = %+v", items)
	}
	items, err = svc.PendingItems(a.app, coretest.HouseA, listSuperA, coretest.Carol)
	if err != nil || len(items) != 1 || items[0].ID != itemBreadA {
		t.Fatalf("PendingItems Súper = %+v, %v", items, err)
	}
	// Farmacia only has a checked item.
	items, err = svc.PendingItems(a.app, coretest.HouseA, listFarmA, coretest.Alice)
	if err != nil || items == nil || len(items) != 0 {
		t.Fatalf("PendingItems Farmacia = %#v, %v", items, err)
	}
	// Items added through the service are pending, with quantity and unit.
	if _, err := svc.AddItems(a.app, shopping.AddItemsInput{HouseholdID: coretest.HouseA, ListID: listFarmA, ActorID: coretest.Alice,
		Items: []shopping.NewItem{{Name: "Tiritas", Quantity: 2, Unit: "caja"}}}); err != nil {
		t.Fatal(err)
	}
	items, err = svc.PendingItems(a.app, coretest.HouseA, listFarmA, coretest.Alice)
	if err != nil || len(items) != 1 || items[0].Name != "Tiritas" || items[0].Quantity != 2 || items[0].Unit != "caja" {
		t.Fatalf("PendingItems after add = %+v, %v", items, err)
	}

	fail := func(name, house, list, actor string, status int) {
		t.Helper()
		if _, err := svc.PendingItems(a.app, house, list, actor); apiStatus(err) != status {
			t.Fatalf("%s: err = %v, want status %d", name, err, status)
		}
	}
	fail("actor of another house", coretest.HouseA, listSuperA, coretest.Bob, 403)
	fail("trap user on B", coretest.HouseB, listSuperB, coretest.Carol, 403)
	fail("list of another house", coretest.HouseA, listSuperB, coretest.Alice, 400)
	fail("unknown list", coretest.HouseA, "nolist000000000", coretest.Alice, 400)
	fail("module disabled in C", coretest.HouseC, "", coretest.Carol, 403)

	// Reading never creates anything (no default list for C, no items).
	if n := a.count("shopping_lists", nil); n != 3 {
		t.Fatalf("lists = %d, want 3", n)
	}

	if status, _ := a.do(http.MethodPut, "/api/hub/households/"+coretest.HouseA+"/modules/shopping", coretest.Alice, map[string]any{"enabled": false}); status != 200 {
		t.Fatal("disable")
	}
	fail("module disabled in A", coretest.HouseA, "", coretest.Alice, 403)
}
