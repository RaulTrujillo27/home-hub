package shopping_test

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/apis"
	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tools/subscriptions"

	"github.com/raultrujillo27/home-hub/server/internal/core/coretest"
	"github.com/raultrujillo27/home-hub/server/internal/modules/shopping"
)

const fixtureList = "listfixture0000"

func enableAll(t testing.TB, app core.App) {
	enable(t, app, map[string]bool{coretest.HouseA: true, coretest.HouseB: true, coretest.HouseC: true})
}

func TestShoppingListsIsolation(t *testing.T) {
	coretest.AssertIsolation(t, coretest.Case{
		Collection: "shopping_lists",
		Fields:     map[string]any{"name": "Farmacia", "position": 1},
		Setup:      func(app core.App) error { enableAll(t, app); return nil },
		Register:   register,
	})
}

// Items are written only by the backend (sync route and shopping.Service),
// so every generic write is 403. The fixture list belongs to house A; the
// list/household check is a backend hook, covered in TestItemListSameHousehold.
func TestShoppingItemsIsolation(t *testing.T) {
	coretest.AssertIsolation(t, coretest.Case{
		Collection: "shopping_items",
		Fields:     map[string]any{"list": fixtureList, "name": "Leche", "source": "manual"},
		Setup: func(app core.App) error {
			enableAll(t, app)
			coretest.Save(t, app, "shopping_lists", fixtureList, map[string]any{"household": coretest.HouseA, "name": "Súper", "is_default": true})
			return nil
		},
		Register: register,
		ReadOnly: true,
	})
}

func TestShoppingCategoryOrderIsolation(t *testing.T) {
	coretest.AssertIsolation(t, coretest.Case{
		Collection: "shopping_category_order",
		Fields:     map[string]any{"order": shopping.Categories},
		Setup:      func(app core.App) error { enableAll(t, app); return nil },
		Register:   register,
		ReadOnly:   true,
	})
}

func TestShoppingSuggestionsIsolation(t *testing.T) {
	coretest.AssertIsolation(t, coretest.Case{
		Collection: "shopping_suggestions",
		Fields:     map[string]any{"name": "Leche", "name_key": "leche", "uses": 1},
		Setup:      func(app core.App) error { enableAll(t, app); return nil },
		Register:   register,
		ReadOnly:   true,
	})
}

func TestShoppingSyncOpsIsolation(t *testing.T) {
	coretest.AssertIsolation(t, coretest.Case{
		Collection: "shopping_sync_ops",
		Fields:     map[string]any{"op_id": "op-fixture-01", "item": "itemfixture0000", "kind": "update"},
		Setup:      func(app core.App) error { enableAll(t, app); return nil },
		Register:   register,
		ReadOnly:   true,
	})
}

// Module disabled in A: nothing is readable or writable (generic API and
// /api/m), and the data is back intact after re-enabling.
func TestShoppingDisabledBlocksEverything(t *testing.T) {
	w := shoppingWorld(t, false)
	a := newAPI(t, w)
	alice := coretest.Alice

	for _, url := range []string{listsURL, itemsURL, suggestionsURL, orderURL, opsURL} {
		if status, body := a.do(http.MethodGet, url, alice, nil); status != 200 || !strings.Contains(body, `"totalItems":0`) {
			t.Fatalf("list %s while disabled: %d %s", url, status, body)
		}
	}
	if status, _ := a.do(http.MethodGet, itemsURL+"/"+itemMilkA, alice, nil); status != 404 {
		t.Fatalf("view item while disabled: %d", status)
	}
	if status, _ := a.do(http.MethodGet, listsURL+"/"+listSuperA, alice, nil); status != 404 {
		t.Fatalf("view list while disabled: %d", status)
	}
	if status, _ := a.do(http.MethodPost, listsURL, alice, map[string]any{"household": coretest.HouseA, "name": "Nueva"}); status != 400 {
		t.Fatalf("create list while disabled: %d", status)
	}
	if status, _ := a.do(http.MethodPatch, listsURL+"/"+listFarmA, alice, map[string]any{"name": "X"}); status != 404 {
		t.Fatalf("rename list while disabled: %d", status)
	}
	if status, _ := a.do(http.MethodDelete, listsURL+"/"+listFarmA, alice, nil); status != 404 {
		t.Fatalf("delete list while disabled: %d", status)
	}
	notEnabled := "Este módulo no está activado en esta casa"
	for _, r := range []struct{ method, url string }{
		{http.MethodPost, routeURL(coretest.HouseA, "/sync")},
		{http.MethodPost, routeURL(coretest.HouseA, "/lists/"+listSuperA+"/clear-checked")},
		{http.MethodGet, routeURL(coretest.HouseA, "/suggestions?q=le")},
		{http.MethodPut, routeURL(coretest.HouseA, "/category-order")},
	} {
		status, body := a.do(r.method, r.url, alice, map[string]any{"ops": []any{}})
		if status != 403 || !strings.Contains(body, notEnabled) {
			t.Fatalf("%s %s while disabled: %d %s", r.method, r.url, status, body)
		}
	}
	if a.count("shopping_items", dbx.HashExp{"household": coretest.HouseA}) != 3 || a.count("shopping_lists", dbx.HashExp{"household": coretest.HouseA}) != 2 {
		t.Fatal("data changed while disabled")
	}

	// Re-enable: data is back.
	if status, body := a.do(http.MethodPut, "/api/hub/households/"+coretest.HouseA+"/modules/shopping", alice, map[string]any{"enabled": true}); status != 200 {
		t.Fatalf("re-enable: %d %s", status, body)
	}
	if status, body := a.do(http.MethodGet, itemsURL+"/"+itemMilkA, alice, nil); status != 200 || !strings.Contains(body, `"name":"Leche"`) {
		t.Fatalf("item after re-enable: %d %s", status, body)
	}
	if n := a.count("shopping_lists", dbx.HashExp{"household": coretest.HouseA, "is_default": true}); n != 1 {
		t.Fatalf("default lists after re-enable = %d, want 1", n)
	}
}

func TestShoppingRoutesAuth(t *testing.T) {
	w := shoppingWorld(t, true)
	a := newAPI(t, w)
	noAccess := "No tienes acceso a esta casa"
	routes := []struct{ method, url string }{
		{http.MethodPost, "/sync"},
		{http.MethodPost, "/lists/" + listSuperB + "/clear-checked"},
		{http.MethodGet, "/suggestions"},
		{http.MethodDelete, "/suggestions/whatever0000000"},
		{http.MethodPut, "/category-order"},
	}
	for _, r := range routes {
		if status, _ := a.do(r.method, routeURL(coretest.HouseB, r.url), "", nil); status != 401 {
			t.Fatalf("anonymous %s %s: %d", r.method, r.url, status)
		}
		for _, user := range []string{coretest.Alice, coretest.Carol, coretest.Admin} {
			status, body := a.do(r.method, routeURL(coretest.HouseB, r.url), user, map[string]any{"ops": []any{}})
			if status != 403 || !strings.Contains(body, noAccess) {
				t.Fatalf("%s on B %s %s: %d %s", user, r.method, r.url, status, body)
			}
		}
	}
	if a.count("shopping_items", dbx.HashExp{"household": coretest.HouseB}) != 1 {
		t.Fatal("house B items changed")
	}
}

// Realtime events of shopping_items reach only members of the item's house:
// PocketBase checks the collection list rule (rules.ModuleMember) for each
// subscriber. Carol (A + C, the trap user) must not get house B's events.
func TestShoppingRealtimeIsolation(t *testing.T) {
	w := shoppingWorld(t, true)
	a := newAPI(t, w) // binds PocketBase's realtime hooks

	type sub struct {
		user string
		msgs chan subscriptions.Message
	}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	subscribe := func(user string) sub {
		auth, err := a.app.FindRecordById("users", user)
		if err != nil {
			t.Fatal(err)
		}
		c := subscriptions.NewDefaultClient()
		c.Set(apis.RealtimeClientAuthKey, auth)
		c.Subscribe("shopping_items/*", "shopping_lists/*")
		a.app.SubscriptionsBroker().Register(c)
		s := sub{user: user, msgs: make(chan subscriptions.Message, 16)}
		go func() {
			for {
				select {
				case <-ctx.Done():
					return
				case m := <-c.Channel():
					s.msgs <- m
				}
			}
		}()
		return s
	}
	alice, bob, carol := subscribe(coretest.Alice), subscribe(coretest.Bob), subscribe(coretest.Carol)

	expect := func(s sub, id string) {
		t.Helper()
		select {
		case m := <-s.msgs:
			if !strings.Contains(string(m.Data), id) {
				t.Fatalf("%s got %s, want event for %s", s.user, m.Data, id)
			}
		case <-time.After(3 * time.Second):
			t.Fatalf("%s got no event for %s", s.user, id)
		}
	}
	silent := func(s sub) {
		t.Helper()
		select {
		case m := <-s.msgs:
			t.Fatalf("%s got a foreign event: %s", s.user, m.Data)
		case <-time.After(300 * time.Millisecond):
		}
	}

	// Item created in B via sync: only Bob.
	res := a.sync(coretest.HouseB, coretest.Bob, createOp("op-rt-b-0001", "itemrtb00000000", map[string]any{"name": "Secreto de B"}))
	wantStatus(t, "create in B", res[0], "applied")
	expect(bob, "itemrtb00000000")
	silent(alice)
	silent(carol)

	// Item updated in A: Alice and Carol, never Bob.
	res = a.sync(coretest.HouseA, coretest.Alice, updateOp("op-rt-a-0001", itemBreadA, 1, map[string]any{"checked": true}))
	wantStatus(t, "check in A", res[0], "applied")
	expect(alice, itemBreadA)
	expect(carol, itemBreadA)
	silent(bob)
}
