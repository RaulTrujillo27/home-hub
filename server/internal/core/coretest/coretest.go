// Package coretest provides shared test fixtures and the household isolation
// matrix that every module collection must pass (CLAUDE.md rule 2).
package coretest

import (
	"encoding/json"
	"fmt"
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
	// Register (optional) runs on every app returned by App, after the core:
	// e.g. modules.RegisterAll with the modules under test.
	Register func(app core.App) error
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
	if w.Register != nil {
		if err := w.Register(app); err != nil {
			t.Fatal(err)
		}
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
// required `household` relation and read rules that include
// rules.Member("household") (or rules.ModuleMember with the module enabled in
// every house by Setup).
type Case struct {
	Collection string
	// Fields are the extra fields needed for a valid record. The record of
	// house A is created, updated and deleted by Alice (its owner).
	Fields map[string]any
	// Setup runs once on the seed app (e.g. to create a test-only collection).
	Setup func(app core.App) error
	// Register (optional) runs on every scenario app (module hooks/routes).
	Register func(app core.App) error
	// ReadOnly: create/update/delete rules are null (backend only), so every
	// client write, members included, must get 403 and change nothing.
	ReadOnly bool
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
	w.Register = c.Register
	base := "/api/collections/" + c.Collection + "/records"
	// Denied writes: 400 (create) / 404 (update, delete) when a rule rejects
	// the request; 403 for everyone when the rule is null (ReadOnly).
	denyCreate, denyWrite := 400, 404
	if c.ReadOnly {
		denyCreate, denyWrite = 403, 403
	}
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
		{Name: "other house: create in A", Method: http.MethodPost, URL: base, Body: Body(t, with(HouseA)), Headers: w.Auth(Bob), ExpectedStatus: denyCreate, ExpectedContent: []string{`"data":{}`}, AfterTestFunc: count(2)},
		{Name: "other house: update A", Method: http.MethodPatch, URL: base + "/" + RecordA, Body: Body(t, with(HouseB)), Headers: w.Auth(Bob), ExpectedStatus: denyWrite, ExpectedContent: []string{`"data":{}`}, AfterTestFunc: householdIs(RecordA, HouseA)},
		{Name: "other house: delete A", Method: http.MethodDelete, URL: base + "/" + RecordA, Headers: w.Auth(Bob), ExpectedStatus: denyWrite, ExpectedContent: []string{`"data":{}`}, AfterTestFunc: count(2)},
		{Name: "other house: move B to A", Method: http.MethodPatch, URL: base + "/" + RecordB, Body: Body(t, map[string]any{"household": HouseA}), Headers: w.Auth(Bob), ExpectedStatus: denyWrite, ExpectedContent: []string{`"data":{}`}, AfterTestFunc: householdIs(RecordB, HouseB)},
		{Name: "other house: move B to [B,A]", Method: http.MethodPatch, URL: base + "/" + RecordB, Body: Body(t, map[string]any{"household": []string{HouseB, HouseA}}), Headers: w.Auth(Bob), ExpectedStatus: denyWrite, ExpectedContent: []string{`"data":{}`}, AfterTestFunc: householdIs(RecordB, HouseB)},
		{Name: "trap A+C: list hides B", Method: http.MethodGet, URL: base, Headers: w.Auth(Carol), ExpectedStatus: 200, ExpectedContent: []string{idA}, NotExpectedContent: []string{idB}},
		{Name: "trap A+C: view B", Method: http.MethodGet, URL: base + "/" + RecordB, Headers: w.Auth(Carol), ExpectedStatus: 404, ExpectedContent: []string{`"data":{}`}},
		{Name: "trap A+C: create in B", Method: http.MethodPost, URL: base, Body: Body(t, with(HouseB)), Headers: w.Auth(Carol), ExpectedStatus: denyCreate, ExpectedContent: []string{`"data":{}`}, AfterTestFunc: count(2)},
		{Name: "trap A+C: update B", Method: http.MethodPatch, URL: base + "/" + RecordB, Body: Body(t, with(HouseB)), Headers: w.Auth(Carol), ExpectedStatus: denyWrite, ExpectedContent: []string{`"data":{}`}, AfterTestFunc: householdIs(RecordB, HouseB)},
		{Name: "trap A+C: delete B", Method: http.MethodDelete, URL: base + "/" + RecordB, Headers: w.Auth(Carol), ExpectedStatus: denyWrite, ExpectedContent: []string{`"data":{}`}, AfterTestFunc: count(2)},
		{Name: "trap A+C: move A to B", Method: http.MethodPatch, URL: base + "/" + RecordA, Body: Body(t, map[string]any{"household": HouseB}), Headers: w.Auth(Carol), ExpectedStatus: denyWrite, ExpectedContent: []string{`"data":{}`}, AfterTestFunc: householdIs(RecordA, HouseA)},
		{Name: "admin without membership: list", Method: http.MethodGet, URL: base, Headers: w.Auth(Admin), ExpectedStatus: 200, ExpectedContent: []string{`"totalItems":0`}},
		{Name: "admin without membership: view A", Method: http.MethodGet, URL: base + "/" + RecordA, Headers: w.Auth(Admin), ExpectedStatus: 404, ExpectedContent: []string{`"data":{}`}},
		{Name: "anonymous: list", Method: http.MethodGet, URL: base, ExpectedStatus: 200, ExpectedContent: []string{`"totalItems":0`}},
		{Name: "member: view A", Method: http.MethodGet, URL: base + "/" + RecordA, Headers: w.Auth(Alice), ExpectedStatus: 200, ExpectedContent: []string{idA}},
	}
	if c.ReadOnly {
		scenarios = append(scenarios,
			tests.ApiScenario{Name: "member: create in A (read-only)", Method: http.MethodPost, URL: base, Body: Body(t, with(HouseA)), Headers: w.Auth(Alice), ExpectedStatus: 403, ExpectedContent: []string{`"data":{}`}, AfterTestFunc: count(2)},
			tests.ApiScenario{Name: "member: update A (read-only)", Method: http.MethodPatch, URL: base + "/" + RecordA, Body: Body(t, with(HouseA)), Headers: w.Auth(Alice), ExpectedStatus: 403, ExpectedContent: []string{`"data":{}`}},
			tests.ApiScenario{Name: "member: delete A (read-only)", Method: http.MethodDelete, URL: base + "/" + RecordA, Headers: w.Auth(Alice), ExpectedStatus: 403, ExpectedContent: []string{`"data":{}`}, AfterTestFunc: count(2)},
		)
	} else {
		scenarios = append(scenarios,
			tests.ApiScenario{Name: "member: create in A", Method: http.MethodPost, URL: base, Body: Body(t, with(HouseA)), Headers: w.Auth(Alice), ExpectedStatus: 200, ExpectedContent: []string{`"household":"` + HouseA + `"`}, AfterTestFunc: count(3)},
			tests.ApiScenario{Name: "member: update A", Method: http.MethodPatch, URL: base + "/" + RecordA, Body: Body(t, with(HouseA)), Headers: w.Auth(Alice), ExpectedStatus: 200, ExpectedContent: []string{idA}},
			tests.ApiScenario{Name: "member: delete A", Method: http.MethodDelete, URL: base + "/" + RecordA, Headers: w.Auth(Alice), ExpectedStatus: 204, AfterTestFunc: count(1)},
		)
	}
	for _, s := range scenarios {
		s.TestAppFactory = w.App
		s.Test(t)
	}
}

// Run runs the scenarios with factory (unless one sets its own). A scenario
// without ExpectedContent asserts `"status":<code>` for errors and `"id":"`
// for successes (204 has no body).
func Run(t *testing.T, factory func(testing.TB) *tests.TestApp, scenarios []tests.ApiScenario) {
	t.Helper()
	for _, s := range scenarios {
		if s.TestAppFactory == nil {
			s.TestAppFactory = factory
		}
		if len(s.ExpectedContent) == 0 && s.ExpectedStatus != http.StatusNoContent {
			if s.ExpectedStatus >= 400 {
				s.ExpectedContent = []string{fmt.Sprintf(`"status":%d`, s.ExpectedStatus)}
			} else {
				s.ExpectedContent = []string{`"id":"`}
			}
		}
		s.Test(t)
	}
}

// OwnerCase describes a per-person collection without `household` (a
// reasoned exception to rule 2, e.g. push subscriptions): a required `user`
// relation and rules that only let that user read it.
type OwnerCase struct {
	Collection string
	// Fields returns the fields (besides "user") of a valid record owned by
	// user. Values that must be unique should depend on user.
	Fields func(user string) map[string]any
	// Setup runs once on the seed app.
	Setup func(app core.App) error
	// Register (optional) runs on every scenario app.
	Register func(app core.App) error
	// ReadOnly: create/update/delete rules are null (only routes or the
	// backend write), so every client write, the owner's included, gets 403.
	ReadOnly bool
	// BackendOnly: every rule is null: nobody, the owner included, can list
	// or view it through the records API.
	BackendOnly bool
}

// AssertOwnerOnly runs the owner matrix: another person (Bob), someone who
// shares a household with the owner (Carol, member of A like Alice), a
// platform admin and a guest cannot list, view, create, update or delete the
// owner's records nor give their own to the owner; the owner reads her own
// (unless BackendOnly). Alice owns RecordA and Bob owns RecordB.
func AssertOwnerOnly(t *testing.T, c OwnerCase) {
	t.Helper()
	with := func(user string) map[string]any {
		data := map[string]any{"user": user}
		for k, v := range c.Fields(user) {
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
		Save(t, app, c.Collection, RecordA, with(Alice))
		Save(t, app, c.Collection, RecordB, with(Bob))
		return nil
	})
	w.Register = c.Register
	base := "/api/collections/" + c.Collection + "/records"
	readOnly := c.ReadOnly || c.BackendOnly
	denyCreate, denyWrite := 400, 404
	if readOnly {
		denyCreate, denyWrite = 403, 403
	}
	denyList, denyView := 200, 404
	if c.BackendOnly {
		denyList, denyView = 403, 403
	}
	ownerIs := func(id, user string) func(testing.TB, *tests.TestApp, *http.Response) {
		return func(t testing.TB, app *tests.TestApp, _ *http.Response) {
			r, err := app.FindRecordById(c.Collection, id)
			if err != nil {
				t.Fatalf("record %s: %v", id, err)
			}
			if got := r.GetString("user"); got != user {
				t.Fatalf("record %s now belongs to %q, want %q", id, got, user)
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
	listHidesA := func(name, user string) tests.ApiScenario {
		s := tests.ApiScenario{Name: name, Method: http.MethodGet, URL: base, Headers: w.Auth(user), ExpectedStatus: denyList, NotExpectedContent: []string{idA}}
		if user == "" {
			s.Headers = nil
		}
		if c.BackendOnly {
			s.ExpectedContent = []string{`"data":{}`}
		} else {
			s.ExpectedContent = []string{`"items":`}
		}
		return s
	}
	viewA := func(name, user string) tests.ApiScenario {
		s := tests.ApiScenario{Name: name, Method: http.MethodGet, URL: base + "/" + RecordA, Headers: w.Auth(user), ExpectedStatus: denyView, ExpectedContent: []string{`"data":{}`}, NotExpectedContent: []string{idA}}
		if user == "" {
			s.Headers = nil
		}
		return s
	}
	scenarios := []tests.ApiScenario{
		listHidesA("other person: list hides A", Bob),
		viewA("other person: view A", Bob),
		{Name: "other person: create for A's owner", Method: http.MethodPost, URL: base, Body: Body(t, with(Alice)), Headers: w.Auth(Bob), ExpectedStatus: denyCreate, ExpectedContent: []string{`"data":{}`}, AfterTestFunc: count(2)},
		{Name: "other person: update A", Method: http.MethodPatch, URL: base + "/" + RecordA, Body: Body(t, map[string]any{"user": Bob}), Headers: w.Auth(Bob), ExpectedStatus: denyWrite, ExpectedContent: []string{`"data":{}`}, AfterTestFunc: ownerIs(RecordA, Alice)},
		{Name: "other person: delete A", Method: http.MethodDelete, URL: base + "/" + RecordA, Headers: w.Auth(Bob), ExpectedStatus: denyWrite, ExpectedContent: []string{`"data":{}`}, AfterTestFunc: count(2)},
		{Name: "other person: give B to A's owner", Method: http.MethodPatch, URL: base + "/" + RecordB, Body: Body(t, map[string]any{"user": Alice}), Headers: w.Auth(Bob), ExpectedStatus: denyWrite, ExpectedContent: []string{`"data":{}`}, AfterTestFunc: ownerIs(RecordB, Bob)},
		listHidesA("same household: list hides A", Carol),
		viewA("same household: view A", Carol),
		{Name: "same household: update A", Method: http.MethodPatch, URL: base + "/" + RecordA, Body: Body(t, map[string]any{"user": Carol}), Headers: w.Auth(Carol), ExpectedStatus: denyWrite, ExpectedContent: []string{`"data":{}`}, AfterTestFunc: ownerIs(RecordA, Alice)},
		{Name: "same household: delete A", Method: http.MethodDelete, URL: base + "/" + RecordA, Headers: w.Auth(Carol), ExpectedStatus: denyWrite, ExpectedContent: []string{`"data":{}`}, AfterTestFunc: count(2)},
		listHidesA("admin: list hides A", Admin),
		viewA("admin: view A", Admin),
		listHidesA("anonymous: list hides A", ""),
		viewA("anonymous: view A", ""),
	}
	if c.BackendOnly {
		scenarios = append(scenarios,
			tests.ApiScenario{Name: "owner: list (backend only)", Method: http.MethodGet, URL: base, Headers: w.Auth(Alice), ExpectedStatus: 403, ExpectedContent: []string{`"data":{}`}, NotExpectedContent: []string{idA}},
			tests.ApiScenario{Name: "owner: view A (backend only)", Method: http.MethodGet, URL: base + "/" + RecordA, Headers: w.Auth(Alice), ExpectedStatus: 403, ExpectedContent: []string{`"data":{}`}, NotExpectedContent: []string{idA}},
		)
	} else {
		scenarios = append(scenarios,
			tests.ApiScenario{Name: "owner: list shows only A", Method: http.MethodGet, URL: base, Headers: w.Auth(Alice), ExpectedStatus: 200, ExpectedContent: []string{idA}, NotExpectedContent: []string{idB}},
			tests.ApiScenario{Name: "owner: view A", Method: http.MethodGet, URL: base + "/" + RecordA, Headers: w.Auth(Alice), ExpectedStatus: 200, ExpectedContent: []string{idA}},
		)
	}
	if readOnly {
		scenarios = append(scenarios,
			tests.ApiScenario{Name: "owner: create (read-only)", Method: http.MethodPost, URL: base, Body: Body(t, with(Alice)), Headers: w.Auth(Alice), ExpectedStatus: 403, ExpectedContent: []string{`"data":{}`}, AfterTestFunc: count(2)},
			tests.ApiScenario{Name: "owner: update A (read-only)", Method: http.MethodPatch, URL: base + "/" + RecordA, Body: Body(t, map[string]any{"user": Bob}), Headers: w.Auth(Alice), ExpectedStatus: 403, ExpectedContent: []string{`"data":{}`}, AfterTestFunc: ownerIs(RecordA, Alice)},
			tests.ApiScenario{Name: "owner: delete A (read-only)", Method: http.MethodDelete, URL: base + "/" + RecordA, Headers: w.Auth(Alice), ExpectedStatus: 403, ExpectedContent: []string{`"data":{}`}, AfterTestFunc: count(2)},
		)
	}
	for _, s := range scenarios {
		s.TestAppFactory = w.App
		s.Test(t)
	}
}
