// Package coretest provides shared test fixtures and the household isolation
// matrix that every module collection must pass (CLAUDE.md rule 2).
package coretest

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tests"

	hubcore "github.com/raultrujillo27/home-hub/server/internal/core"
)

// Fixed fixture ids. Alice owns A; Bob owns B; Carol is a member of A and
// owner of C (the trap user); Admin is a platform admin without memberships.
const (
	HouseA = "housea000000000"
	HouseB = "houseb000000000"
	HouseC = "housec000000000"

	Alice = "useralice000000"
	Bob   = "userbob00000000"
	Carol = "usercarol000000"
	Admin = "useradmin000000"

	MembershipAliceA = "mshipalicea0000"
	MembershipBobB   = "mshipbobb000000"
	MembershipCarolA = "mshipcarola0000"
	MembershipCarolC = "mshipcarolc0000"

	// RecordA and RecordB are seeded by AssertIsolation in houses A and B.
	RecordA = "recorda00000000"
	RecordB = "recordb00000000"
)

// World is a seeded data dir cloned into a fresh app for every scenario.
type World struct {
	dir    string
	tokens map[string]string
}

// NewWorld seeds users, houses and memberships, then runs setup (optional).
func NewWorld(t testing.TB, setup func(app core.App) error) *World {
	t.Helper()
	w := &World{dir: t.TempDir(), tokens: map[string]string{}}
	app := core.NewBaseApp(core.BaseAppConfig{DataDir: w.dir, EncryptionEnv: "pb_test_env"})
	if err := app.Bootstrap(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := app.ResetBootstrapState(); err != nil {
			t.Fatal(err)
		}
	}()
	if err := app.RunAllMigrations(); err != nil {
		t.Fatal(err)
	}
	if err := hubcore.Register(app); err != nil {
		t.Fatal(err)
	}

	users := map[string]string{Alice: "user", Bob: "user", Carol: "user", Admin: "admin"}
	for id, role := range users {
		u := newRecord(t, app, "users", id, map[string]any{"name": id, "platform_role": role})
		u.SetEmail(id + "@example.test")
		u.SetRandomPassword()
		if err := app.Save(u); err != nil {
			t.Fatal(err)
		}
		token, err := u.NewAuthToken()
		if err != nil {
			t.Fatal(err)
		}
		w.tokens[id] = token
	}
	for _, h := range []string{HouseA, HouseB, HouseC} {
		Save(t, app, "households", h, map[string]any{"name": h, "timezone": "Europe/Madrid", "currency": "EUR"})
	}
	for id, m := range map[string][3]string{
		MembershipAliceA: {Alice, HouseA, "owner"},
		MembershipBobB:   {Bob, HouseB, "owner"},
		MembershipCarolA: {Carol, HouseA, "member"},
		MembershipCarolC: {Carol, HouseC, "owner"},
	} {
		Save(t, app, "memberships", id, map[string]any{"user": m[0], "household": m[1], "role": m[2]})
	}
	if setup != nil {
		if err := setup(app); err != nil {
			t.Fatal(err)
		}
	}
	return w
}

// App is an ApiScenario.TestAppFactory returning a fresh clone of the world.
func (w *World) App(t testing.TB) *tests.TestApp {
	app, err := tests.NewTestApp(w.dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := hubcore.Register(app); err != nil {
		t.Fatal(err)
	}
	return app
}

// Auth returns the request headers authenticating as the given fixture user.
func (w *World) Auth(user string) map[string]string {
	return map[string]string{"Authorization": w.tokens[user]}
}

// Save creates a record with a fixed id in the given collection.
func Save(t testing.TB, app core.App, collection, id string, data map[string]any) *core.Record {
	t.Helper()
	r := newRecord(t, app, collection, id, data)
	if err := app.Save(r); err != nil {
		t.Fatalf("save %s/%s: %v", collection, id, err)
	}
	return r
}

func newRecord(t testing.TB, app core.App, collection, id string, data map[string]any) *core.Record {
	t.Helper()
	c, err := app.FindCollectionByNameOrId(collection)
	if err != nil {
		t.Fatal(err)
	}
	r := core.NewRecord(c)
	r.Id = id
	r.Load(data)
	return r
}

// Body encodes a JSON request body.
func Body(t testing.TB, data map[string]any) *strings.Reader {
	t.Helper()
	b, err := json.Marshal(data)
	if err != nil {
		t.Fatal(err)
	}
	return strings.NewReader(string(b))
}

// Case describes a module collection to check. The collection must have a
// required `household` relation and use rules.Member("household").
type Case struct {
	Collection string
	// Fields are the extra fields needed for a valid record.
	Fields map[string]any
	// Setup runs once on the seed app (e.g. to create a test-only collection).
	Setup func(app core.App) error
}

// AssertIsolation runs the isolation matrix: a member of B (and the trap user,
// member of A and C, against B) cannot list/view/create/update/delete records
// of a house they do not belong to, nor move a record into it; a platform admin
// without membership sees nothing; a member of A has full access to A.
func AssertIsolation(t *testing.T, c Case) {
	t.Helper()
	with := func(house string) map[string]any {
		data := map[string]any{"household": house}
		for k, v := range c.Fields {
			data[k] = v
		}
		return data
	}
	w := NewWorld(t, func(app core.App) error {
		if c.Setup != nil {
			if err := c.Setup(app); err != nil {
				return err
			}
		}
		Save(t, app, c.Collection, RecordA, with(HouseA))
		Save(t, app, c.Collection, RecordB, with(HouseB))
		return nil
	})
	base := "/api/collections/" + c.Collection + "/records"
	householdIs := func(id, house string) func(testing.TB, *tests.TestApp, *http.Response) {
		return func(t testing.TB, app *tests.TestApp, _ *http.Response) {
			r, err := app.FindRecordById(c.Collection, id)
			if err != nil {
				t.Fatalf("record %s: %v", id, err)
			}
			if got := r.GetString("household"); got != house {
				t.Fatalf("record %s moved to household %q, want %q", id, got, house)
			}
		}
	}
	count := func(want int) func(testing.TB, *tests.TestApp, *http.Response) {
		return func(t testing.TB, app *tests.TestApp, _ *http.Response) {
			n, err := app.CountRecords(c.Collection)
			if err != nil {
				t.Fatal(err)
			}
			if int(n) != want {
				t.Fatalf("records = %d, want %d", n, want)
			}
		}
	}
	idA, idB := `"id":"`+RecordA+`"`, `"id":"`+RecordB+`"`
	scenarios := []tests.ApiScenario{
		{Name: "other house: list hides A", Method: http.MethodGet, URL: base, Headers: w.Auth(Bob), ExpectedStatus: 200, ExpectedContent: []string{idB}, NotExpectedContent: []string{idA}},
		{Name: "other house: view A", Method: http.MethodGet, URL: base + "/" + RecordA, Headers: w.Auth(Bob), ExpectedStatus: 404, ExpectedContent: []string{`"data":{}`}},
		{Name: "other house: create in A", Method: http.MethodPost, URL: base, Body: Body(t, with(HouseA)), Headers: w.Auth(Bob), ExpectedStatus: 400, ExpectedContent: []string{`"data":{}`}, AfterTestFunc: count(2)},
		{Name: "other house: update A", Method: http.MethodPatch, URL: base + "/" + RecordA, Body: Body(t, with(HouseB)), Headers: w.Auth(Bob), ExpectedStatus: 404, ExpectedContent: []string{`"data":{}`}, AfterTestFunc: householdIs(RecordA, HouseA)},
		{Name: "other house: delete A", Method: http.MethodDelete, URL: base + "/" + RecordA, Headers: w.Auth(Bob), ExpectedStatus: 404, ExpectedContent: []string{`"data":{}`}, AfterTestFunc: count(2)},
		{Name: "other house: move B to A", Method: http.MethodPatch, URL: base + "/" + RecordB, Body: Body(t, map[string]any{"household": HouseA}), Headers: w.Auth(Bob), ExpectedStatus: 404, ExpectedContent: []string{`"data":{}`}, AfterTestFunc: householdIs(RecordB, HouseB)},
		{Name: "other house: move B to [B,A]", Method: http.MethodPatch, URL: base + "/" + RecordB, Body: Body(t, map[string]any{"household": []string{HouseB, HouseA}}), Headers: w.Auth(Bob), ExpectedStatus: 404, ExpectedContent: []string{`"data":{}`}, AfterTestFunc: householdIs(RecordB, HouseB)},
		{Name: "trap A+C: list hides B", Method: http.MethodGet, URL: base, Headers: w.Auth(Carol), ExpectedStatus: 200, ExpectedContent: []string{idA}, NotExpectedContent: []string{idB}},
		{Name: "trap A+C: view B", Method: http.MethodGet, URL: base + "/" + RecordB, Headers: w.Auth(Carol), ExpectedStatus: 404, ExpectedContent: []string{`"data":{}`}},
		{Name: "trap A+C: create in B", Method: http.MethodPost, URL: base, Body: Body(t, with(HouseB)), Headers: w.Auth(Carol), ExpectedStatus: 400, ExpectedContent: []string{`"data":{}`}, AfterTestFunc: count(2)},
		{Name: "trap A+C: update B", Method: http.MethodPatch, URL: base + "/" + RecordB, Body: Body(t, with(HouseB)), Headers: w.Auth(Carol), ExpectedStatus: 404, ExpectedContent: []string{`"data":{}`}, AfterTestFunc: householdIs(RecordB, HouseB)},
		{Name: "trap A+C: delete B", Method: http.MethodDelete, URL: base + "/" + RecordB, Headers: w.Auth(Carol), ExpectedStatus: 404, ExpectedContent: []string{`"data":{}`}, AfterTestFunc: count(2)},
		{Name: "trap A+C: move A to B", Method: http.MethodPatch, URL: base + "/" + RecordA, Body: Body(t, map[string]any{"household": HouseB}), Headers: w.Auth(Carol), ExpectedStatus: 404, ExpectedContent: []string{`"data":{}`}, AfterTestFunc: householdIs(RecordA, HouseA)},
		{Name: "admin without membership: list", Method: http.MethodGet, URL: base, Headers: w.Auth(Admin), ExpectedStatus: 200, ExpectedContent: []string{`"totalItems":0`}},
		{Name: "admin without membership: view A", Method: http.MethodGet, URL: base + "/" + RecordA, Headers: w.Auth(Admin), ExpectedStatus: 404, ExpectedContent: []string{`"data":{}`}},
		{Name: "anonymous: list", Method: http.MethodGet, URL: base, ExpectedStatus: 200, ExpectedContent: []string{`"totalItems":0`}},
		{Name: "member: view A", Method: http.MethodGet, URL: base + "/" + RecordA, Headers: w.Auth(Alice), ExpectedStatus: 200, ExpectedContent: []string{idA}},
		{Name: "member: create in A", Method: http.MethodPost, URL: base, Body: Body(t, with(HouseA)), Headers: w.Auth(Alice), ExpectedStatus: 200, ExpectedContent: []string{`"household":"` + HouseA + `"`}, AfterTestFunc: count(3)},
		{Name: "member: update A", Method: http.MethodPatch, URL: base + "/" + RecordA, Body: Body(t, with(HouseA)), Headers: w.Auth(Alice), ExpectedStatus: 200, ExpectedContent: []string{idA}},
		{Name: "member: delete A", Method: http.MethodDelete, URL: base + "/" + RecordA, Headers: w.Auth(Alice), ExpectedStatus: 204, AfterTestFunc: count(1)},
	}
	for _, s := range scenarios {
		s.TestAppFactory = w.App
		s.Test(t)
	}
}
