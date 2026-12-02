package shopping_test

import (
	"net/http"
	"testing"

	"github.com/pocketbase/dbx"

	"github.com/raultrujillo27/home-hub/server/internal/core/coretest"
	"github.com/raultrujillo27/home-hub/server/internal/modules/shopping"
)

// #160: the caller chooses the origin. "manual" (D7 of #157) saves the
// products exactly like an add by hand through sync; "" keeps "recipe" for
// meals.
func TestServiceAddItemsSource(t *testing.T) {
	w := shoppingWorld(t, true)
	a := newAPI(t, w)
	svc := shopping.NewService()

	ids, err := svc.AddItems(a.app, shopping.AddItemsInput{
		HouseholdID: coretest.HouseA, ActorID: coretest.Carol, Source: shopping.SourceManual,
		Items: []shopping.NewItem{{Name: "Leche", Quantity: 2, Unit: "l"}},
	})
	if err != nil || len(ids) != 1 {
		t.Fatalf("AddItems manual = %v, %v", ids, err)
	}
	// Same shape as an add by hand (sync).
	hand := a.sync(coretest.HouseA, coretest.Carol, createOp("op-hand-000001", "handmade0000001", map[string]any{"name": "Pan"}))
	wantStatus(t, "sync create", hand[0], "applied")
	got, ref := a.item(ids[0]), a.item("handmade0000001")
	for _, f := range []string{"household", "list", "added_by", "source", "source_ref", "checked", "checked_by", "rev"} {
		if got.GetString(f) != ref.GetString(f) {
			t.Errorf("field %s = %q, by hand %q", f, got.GetString(f), ref.GetString(f))
		}
	}
	if got.GetString("source") != "manual" || got.GetString("added_by") != coretest.Carol || got.GetString("source_ref") != "" {
		t.Fatalf("manual item = %v", got)
	}
	// By hand leaves no activity event: neither does manual.
	if n := a.count("activity", dbx.HashExp{"household": coretest.HouseA, "action": "items_added"}); n != 0 {
		t.Fatalf("items_added events = %d", n)
	}

	// Explicit "recipe" and "" (meals) keep the recipe origin and its event.
	for _, src := range []string{shopping.SourceRecipe, ""} {
		ids, err := svc.AddItems(a.app, shopping.AddItemsInput{
			HouseholdID: coretest.HouseA, ActorID: coretest.Carol, Source: src, SourceRef: "recipe00000001",
			Items: []shopping.NewItem{{Name: "Tomate"}},
		})
		if err != nil || a.item(ids[0]).GetString("source") != "recipe" || a.item(ids[0]).GetString("source_ref") != "recipe00000001" {
			t.Fatalf("source %q: %v %v", src, ids, err)
		}
	}
	if n := a.count("activity", dbx.HashExp{"household": coretest.HouseA, "action": "items_added"}); n != 2 {
		t.Fatalf("recipe items_added events = %d", n)
	}

	before := a.count("shopping_items", nil)
	for name, in := range map[string]shopping.AddItemsInput{
		"unknown source":     {HouseholdID: coretest.HouseA, ActorID: coretest.Alice, Source: "assistant", Items: []shopping.NewItem{{Name: "Sal"}}},
		"uppercase source":   {HouseholdID: coretest.HouseA, ActorID: coretest.Alice, Source: "Manual", Items: []shopping.NewItem{{Name: "Sal"}}},
		"manual with a ref":  {HouseholdID: coretest.HouseA, ActorID: coretest.Alice, Source: shopping.SourceManual, SourceRef: "x", Items: []shopping.NewItem{{Name: "Sal"}}},
		"manual bad product": {HouseholdID: coretest.HouseA, ActorID: coretest.Alice, Source: shopping.SourceManual, Items: []shopping.NewItem{{Name: "Sal"}, {Name: ""}}},
		"manual foreign list": {HouseholdID: coretest.HouseA, ActorID: coretest.Alice, Source: shopping.SourceManual, ListID: listSuperB,
			Items: []shopping.NewItem{{Name: "Sal"}}},
	} {
		if _, err := svc.AddItems(a.app, in); apiStatus(err) != 400 {
			t.Errorf("%s: err = %v, want 400", name, err)
		}
	}
	if a.count("shopping_items", nil) != before {
		t.Fatal("rejected AddItems created items")
	}
}

// Isolation with origin manual: actor of another house, house without the
// module, and the module disabled → 403 and nothing saved.
func TestServiceAddItemsManualIsolation(t *testing.T) {
	w := shoppingWorld(t, true)
	a := newAPI(t, w)
	svc := shopping.NewService()
	in := func(house, actor string) shopping.AddItemsInput {
		return shopping.AddItemsInput{HouseholdID: house, ActorID: actor, Source: shopping.SourceManual, Items: []shopping.NewItem{{Name: "Sal"}}}
	}
	before := a.count("shopping_items", nil)
	for name, c := range map[string]shopping.AddItemsInput{
		"actor of B into A":     in(coretest.HouseA, coretest.Bob),
		"actor of A into B":     in(coretest.HouseB, coretest.Alice),
		"module not on in C":    in(coretest.HouseC, coretest.Carol),
		"unknown actor":         in(coretest.HouseA, "nobody000000000"),
		"platform admin not in": in(coretest.HouseA, coretest.Admin),
	} {
		if _, err := svc.AddItems(a.app, c); apiStatus(err) != 403 {
			t.Errorf("%s: err = %v, want 403", name, err)
		}
	}
	if status, _ := a.do(http.MethodPut, "/api/hub/households/"+coretest.HouseA+"/modules/shopping", coretest.Alice, map[string]any{"enabled": false}); status != 200 {
		t.Fatal("disable")
	}
	if _, err := svc.AddItems(a.app, in(coretest.HouseA, coretest.Alice)); apiStatus(err) != 403 {
		t.Errorf("module disabled: err = %v, want 403", err)
	}
	if a.count("shopping_items", nil) != before {
		t.Fatal("rejected AddItems created items")
	}
}
