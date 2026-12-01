package shopping_test

import (
	"strings"
	"testing"
	"time"

	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"

	"github.com/raultrujillo27/home-hub/server/internal/core/coretest"
	"github.com/raultrujillo27/home-hub/server/internal/core/notify"
	"github.com/raultrujillo27/home-hub/server/internal/modules/shopping"
)

const (
	erin      = "usererin0000000" // third member of A ("Eva")
	dave      = "userdave0000000" // second member of B
	typeItems = "shopping.items_added"
)

// setupPush adds the push fixtures to app.
func setupPush(t testing.TB, app core.App) {
	t.Helper()
	coretest.AddUser(t, app, erin, "Erin")
	coretest.AddUser(t, app, dave, "Dave")
	coretest.Save(t, app, "memberships", "", map[string]any{"user": erin, "household": coretest.HouseA, "role": "member", "nickname": "Eva"})
	coretest.Save(t, app, "memberships", "", map[string]any{"user": dave, "household": coretest.HouseB, "role": "member"})
	for id, nick := range map[string]string{coretest.MembershipAliceA: "Ana", coretest.MembershipCarolA: "Luis"} {
		m, err := app.FindRecordById("memberships", id)
		if err != nil {
			t.Fatal(err)
		}
		m.Set("nickname", nick)
		if err := app.Save(m); err != nil {
			t.Fatal(err)
		}
	}
	for h, name := range map[string]string{coretest.HouseA: "Casa A", coretest.HouseB: "Casa B", coretest.HouseC: "Casa C"} {
		r, err := app.FindRecordById("households", h)
		if err != nil {
			t.Fatal(err)
		}
		r.Set("name", name)
		if err := app.Save(r); err != nil {
			t.Fatal(err)
		}
	}
	bob, err := app.FindRecordById("users", coretest.Bob)
	if err != nil {
		t.Fatal(err)
	}
	bob.Set("name", "Bob")
	if err := app.Save(bob); err != nil {
		t.Fatal(err)
	}
	enable(t, app, map[string]bool{coretest.HouseC: true})
}

func wantOn(t testing.TB, app core.App, users ...string) {
	t.Helper()
	for _, u := range users {
		coretest.Save(t, app, "push_preferences", "", map[string]any{"user": u, "type": typeItems, "enabled": true})
	}
}

// pushAPI is an api over the shopping world with the push fixtures, push on
// and the clock at t0.
func pushAPI(t *testing.T) (*api, *coretest.PushRecorder, *coretest.Clock) {
	t.Helper()
	w := shoppingWorld(t, true)
	a := newAPI(t, w)
	setupPush(t, a.app)
	rec, clock := coretest.EnablePush(a.app, t0)
	return a, rec, clock
}

var t0 = time.Now().UTC().Truncate(time.Second)

func addOp(n int, name string, fields map[string]any) map[string]any {
	f := map[string]any{"name": name}
	for k, v := range fields {
		f[k] = v
	}
	id := "itempush" + strings.Repeat("0", 7-len(itoa(n))) + itoa(n)
	return createOp("op-push-"+itoa(n), id, f)
}

func itoa(n int) string {
	const digits = "0123456789"
	if n < 10 {
		return digits[n : n+1]
	}
	return itoa(n/10) + digits[n%10:n%10+1]
}

func TestShoppingItemsAddedOffByDefault(t *testing.T) {
	a, _, _ := pushAPI(t)
	a.sync(coretest.HouseA, coretest.Alice, addOp(1, "Huevos", nil), addOp(2, "Harina", nil))
	if ps := coretest.Pushes(t, a.app, typeItems); len(ps) != 0 {
		t.Fatalf("off by default, got %+v", ps)
	}
}

func TestShoppingItemsAddedGrouped(t *testing.T) {
	a, rec, clock := pushAPI(t)
	wantOn(t, a.app, coretest.Alice, coretest.Carol, erin, coretest.Bob, dave)

	// Ana adds 3 to Súper (default list) and 1 more, in two syncs.
	a.sync(coretest.HouseA, coretest.Alice, addOp(1, "Huevos", nil), addOp(2, "Harina", nil), addOp(3, "Azúcar", nil))
	clock.Add(time.Minute)
	a.sync(coretest.HouseA, coretest.Alice, addOp(4, "Sal", map[string]any{"list": listSuperA}))
	ps := coretest.Pushes(t, a.app, typeItems)
	got := map[string]coretest.Push{}
	for _, p := range ps {
		got[p.User] = p
	}
	if len(ps) != 2 || got[coretest.Alice].User != "" {
		t.Fatalf("pushes = %+v (the one who adds gets nothing)", ps)
	}
	for _, u := range []string{coretest.Carol, erin} {
		p := got[u]
		if p.Count != 4 || p.Title != "Casa A · Compra" || p.Body != "Ana ha añadido 4 cosas a Súper" ||
			p.URL != "/h/"+coretest.HouseA+"/shopping" || p.Tag != "shopping-"+coretest.HouseA ||
			p.Topic != "shopping-"+coretest.HouseA || p.Household != coretest.HouseA || p.Status != "pending" {
			t.Fatalf("%s: %+v", u, p)
		}
		if !p.ExpiresAt.Equal(clock.Now().Add(2 * time.Hour)) {
			t.Fatalf("expires = %s", p.ExpiresAt)
		}
		if strings.Contains(p.Title+p.Body, "Huevos") || strings.Contains(p.Title+p.Body, "Sal") {
			t.Fatalf("product names on the lock screen: %q", p.Body)
		}
	}

	// Luis adds 2 more, one to Farmacia: two people, two lists.
	a.sync(coretest.HouseA, coretest.Carol, addOp(5, "Tiritas", map[string]any{"list": listFarmA}), addOp(6, "Pan", nil))
	ps = coretest.Pushes(t, a.app, typeItems)
	got = map[string]coretest.Push{}
	for _, p := range ps {
		got[p.User] = p
	}
	if p := got[erin]; p.Count != 6 || p.Body != "Ana y Luis han añadido 6 cosas" {
		t.Fatalf("erin = %+v", p)
	}
	// Ana only counts Luis's; Luis still only Ana's 4.
	if p := got[coretest.Alice]; p.Count != 2 || p.Body != "Luis ha añadido 2 cosas" {
		t.Fatalf("alice = %+v", p)
	}
	if p := got[coretest.Carol]; p.Count != 4 {
		t.Fatalf("carol = %+v", p)
	}
	// Isolation: Bob and Dave (B) and nobody through C.
	for _, p := range ps {
		if p.Household != coretest.HouseA || p.User == coretest.Bob || p.User == dave {
			t.Fatalf("leak: %+v", p)
		}
	}

	// Checking and deleting never notify (D9).
	a.sync(coretest.HouseA, coretest.Alice, updateOp("op-push-check", itemBreadA, 1, map[string]any{"checked": true}), deleteOp("op-push-del", "itempush0000001"))
	if p := byUser(coretest.Pushes(t, a.app, typeItems))[coretest.Carol]; p.Count != 4 {
		t.Fatalf("after check/delete carol = %+v", p)
	}

	// One notice after the calm; then at most one every 30 min.
	coretest.Subscribe(t, a.app, coretest.Carol)
	clock.Add(2 * time.Minute)
	if err := notify.Dispatch(a.app); err != nil {
		t.Fatal(err)
	}
	if n := len(rec.All()); n != 1 {
		t.Fatalf("sent = %d", n)
	}
	sentAt := clock.Now()
	a.sync(coretest.HouseA, coretest.Alice, addOp(7, "Leche", nil))
	clock.Add(5 * time.Minute)
	if err := notify.Dispatch(a.app); err != nil {
		t.Fatal(err)
	}
	if n := len(rec.All()); n != 1 {
		t.Fatalf("within 30 min sent = %d", n)
	}
	var pending *coretest.Push
	for _, p := range coretest.Pushes(t, a.app, typeItems) {
		if p.User == coretest.Carol && p.Status == "pending" {
			pending = &p
		}
	}
	if pending == nil || pending.Count != 1 || pending.NotBefore.Before(sentAt.Add(30*time.Minute)) {
		t.Fatalf("next carol = %+v", pending)
	}
	clock.Set(sentAt.Add(30 * time.Minute))
	if err := notify.Dispatch(a.app); err != nil {
		t.Fatal(err)
	}
	if n := len(rec.All()); n != 2 {
		t.Fatalf("after 30 min sent = %d", n)
	}
}

func byUser(ps []coretest.Push) map[string]coretest.Push {
	out := map[string]coretest.Push{}
	for _, p := range ps {
		if p.Status == "pending" {
			out[p.User] = p
		}
	}
	return out
}

// Items added from meals (Service.AddItems) count for whoever sends the menu.
func TestShoppingItemsAddedFromService(t *testing.T) {
	a, _, _ := pushAPI(t)
	wantOn(t, a.app, coretest.Alice, coretest.Carol, erin)
	_, err := shopping.NewService().AddItems(a.app, shopping.AddItemsInput{
		HouseholdID: coretest.HouseA, ActorID: coretest.Carol, ListID: listFarmA, SourceRef: "recipe1",
		Items: []shopping.NewItem{{Name: "Tomate"}, {Name: "Cebolla"}, {Name: "Ajo"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	got := byUser(coretest.Pushes(t, a.app, typeItems))
	if len(got) != 2 || got[coretest.Alice].Body != "Luis ha añadido 3 cosas a Farmacia" || got[erin].Count != 3 {
		t.Fatalf("pushes = %+v", got)
	}
}

// Isolation: what is added in B never reaches A nor Carol (A+C).
func TestShoppingItemsAddedIsolation(t *testing.T) {
	a, _, _ := pushAPI(t)
	wantOn(t, a.app, coretest.Alice, coretest.Carol, erin, coretest.Bob, dave)
	a.sync(coretest.HouseB, coretest.Bob, addOp(1, "Cosa secreta", nil))
	ps := coretest.Pushes(t, a.app, typeItems)
	if len(ps) != 1 || ps[0].User != dave || ps[0].Household != coretest.HouseB || ps[0].Title != "Casa B · Compra" {
		t.Fatalf("pushes = %+v", ps)
	}
	// Bob has no nickname: his account name; never his email.
	if ps[0].Body != "Bob ha añadido 1 cosa a Súper" {
		t.Fatalf("body = %q", ps[0].Body)
	}
	// Carol adds in C (alone there): nobody, and nothing goes to A.
	_, err := shopping.NewService().AddItems(a.app, shopping.AddItemsInput{
		HouseholdID: coretest.HouseC, ActorID: coretest.Carol, Items: []shopping.NewItem{{Name: "Cosa de C"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	n, err := a.app.CountRecords("push_deliveries", dbx.HashExp{"type": typeItems})
	if err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatalf("deliveries = %d", n)
	}
}
