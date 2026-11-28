package core_test

import (
	"net/http"
	"testing"

	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tests"

	"github.com/raultrujillo27/home-hub/server/internal/core/coretest"
	"github.com/raultrujillo27/home-hub/server/internal/core/rules"
)

// testCollection creates a module-like collection that exists only in tests.
func testCollection(name, rule string) func(app core.App) error {
	return func(app core.App) error {
		households, err := app.FindCollectionByNameOrId("households")
		if err != nil {
			return err
		}
		c := core.NewBaseCollection(name)
		c.Fields.Add(
			&core.RelationField{Name: "household", CollectionId: households.Id, Required: true, MaxSelect: 1, CascadeDelete: true},
			&core.TextField{Name: "title"},
		)
		c.ListRule, c.ViewRule, c.CreateRule, c.UpdateRule, c.DeleteRule = &rule, &rule, &rule, &rule, &rule
		return app.Save(c)
	}
}

func TestMemberRuleIsolation(t *testing.T) {
	coretest.AssertIsolation(t, coretest.Case{
		Collection: "isolation_items",
		Fields:     map[string]any{"title": "x"},
		Setup:      testCollection("isolation_items", rules.Member("household")),
	})
}

func TestHouseholdOwnerRule(t *testing.T) {
	w := coretest.NewWorld(t, func(app core.App) error {
		if err := testCollection("owner_items", rules.HouseholdOwner("household"))(app); err != nil {
			return err
		}
		coretest.Save(t, app, "owner_items", coretest.RecordA, map[string]any{"household": coretest.HouseA})
		return nil
	})
	url := "/api/collections/owner_items/records"
	scenarios := []tests.ApiScenario{
		{Name: "owner views", Method: http.MethodGet, URL: url + "/" + coretest.RecordA, Headers: w.Auth(coretest.Alice), ExpectedStatus: 200, ExpectedContent: []string{coretest.RecordA}},
		{Name: "member cannot view", Method: http.MethodGet, URL: url + "/" + coretest.RecordA, Headers: w.Auth(coretest.Carol), ExpectedStatus: 404, ExpectedContent: []string{`"data":{}`}},
		{Name: "member cannot create", Method: http.MethodPost, URL: url, Body: coretest.Body(t, map[string]any{"household": coretest.HouseA}), Headers: w.Auth(coretest.Carol), ExpectedStatus: 400, ExpectedContent: []string{`"data":{}`}},
		{Name: "owner of another house cannot create in A", Method: http.MethodPost, URL: url, Body: coretest.Body(t, map[string]any{"household": coretest.HouseA}), Headers: w.Auth(coretest.Bob), ExpectedStatus: 400, ExpectedContent: []string{`"data":{}`}},
		{Name: "owner creates", Method: http.MethodPost, URL: url, Body: coretest.Body(t, map[string]any{"household": coretest.HouseA}), Headers: w.Auth(coretest.Alice), ExpectedStatus: 200, ExpectedContent: []string{coretest.HouseA}},
	}
	for _, s := range scenarios {
		s.TestAppFactory = w.App
		s.Test(t)
	}
}

func TestCoreCollectionsIsolation(t *testing.T) {
	w := coretest.NewWorld(t, nil)
	api := "/api/collections/"
	forbidden := []string{`"data":{}`}
	scenarios := []tests.ApiScenario{
		// households
		{Name: "households: member lists own", Method: http.MethodGet, URL: api + "households/records", Headers: w.Auth(coretest.Carol), ExpectedStatus: 200, ExpectedContent: []string{coretest.HouseA, coretest.HouseC}, NotExpectedContent: []string{coretest.HouseB}},
		{Name: "households: other house view", Method: http.MethodGet, URL: api + "households/records/" + coretest.HouseA, Headers: w.Auth(coretest.Bob), ExpectedStatus: 404, ExpectedContent: forbidden},
		{Name: "households: trap view", Method: http.MethodGet, URL: api + "households/records/" + coretest.HouseB, Headers: w.Auth(coretest.Carol), ExpectedStatus: 404, ExpectedContent: forbidden},
		{Name: "households: admin without membership", Method: http.MethodGet, URL: api + "households/records", Headers: w.Auth(coretest.Admin), ExpectedStatus: 200, ExpectedContent: []string{`"totalItems":0`}},
		{Name: "households: create", Method: http.MethodPost, URL: api + "households/records", Body: coretest.Body(t, map[string]any{"name": "x", "timezone": "UTC", "currency": "EUR"}), Headers: w.Auth(coretest.Alice), ExpectedStatus: 403, ExpectedContent: forbidden},
		{Name: "households: update", Method: http.MethodPatch, URL: api + "households/records/" + coretest.HouseA, Body: coretest.Body(t, map[string]any{"name": "x"}), Headers: w.Auth(coretest.Alice), ExpectedStatus: 403, ExpectedContent: forbidden},
		{Name: "households: delete", Method: http.MethodDelete, URL: api + "households/records/" + coretest.HouseA, Headers: w.Auth(coretest.Alice), ExpectedStatus: 403, ExpectedContent: forbidden},
		// memberships
		{Name: "memberships: member lists own houses", Method: http.MethodGet, URL: api + "memberships/records", Headers: w.Auth(coretest.Alice), ExpectedStatus: 200, ExpectedContent: []string{coretest.MembershipAliceA, coretest.MembershipCarolA}, NotExpectedContent: []string{coretest.MembershipBobB, coretest.MembershipCarolC}},
		{Name: "memberships: trap lists", Method: http.MethodGet, URL: api + "memberships/records", Headers: w.Auth(coretest.Carol), ExpectedStatus: 200, NotExpectedContent: []string{coretest.MembershipBobB}, ExpectedContent: []string{coretest.MembershipCarolC}},
		{Name: "memberships: other house view", Method: http.MethodGet, URL: api + "memberships/records/" + coretest.MembershipAliceA, Headers: w.Auth(coretest.Bob), ExpectedStatus: 404, ExpectedContent: forbidden},
		{Name: "memberships: create", Method: http.MethodPost, URL: api + "memberships/records", Body: coretest.Body(t, map[string]any{"user": coretest.Bob, "household": coretest.HouseA, "role": "member"}), Headers: w.Auth(coretest.Alice), ExpectedStatus: 403, ExpectedContent: forbidden},
		{Name: "memberships: update role", Method: http.MethodPatch, URL: api + "memberships/records/" + coretest.MembershipCarolA, Body: coretest.Body(t, map[string]any{"role": "owner"}), Headers: w.Auth(coretest.Carol), ExpectedStatus: 403, ExpectedContent: forbidden},
		{Name: "memberships: delete", Method: http.MethodDelete, URL: api + "memberships/records/" + coretest.MembershipCarolA, Headers: w.Auth(coretest.Alice), ExpectedStatus: 403, ExpectedContent: forbidden},
		// backend-only collections
		{Name: "household_codes: no api access", Method: http.MethodGet, URL: api + "household_codes/records", Headers: w.Auth(coretest.Admin), ExpectedStatus: 403, ExpectedContent: forbidden},
		{Name: "access_links: no api access", Method: http.MethodGet, URL: api + "access_links/records", Headers: w.Auth(coretest.Admin), ExpectedStatus: 403, ExpectedContent: forbidden},
		// users
		{Name: "users: anonymous signup closed", Method: http.MethodPost, URL: api + "users/records", Body: coretest.Body(t, map[string]any{"email": "x@example.test", "password": "12345678aA", "passwordConfirm": "12345678aA"}), ExpectedStatus: 403, ExpectedContent: forbidden},
		{Name: "users: authenticated signup closed", Method: http.MethodPost, URL: api + "users/records", Body: coretest.Body(t, map[string]any{"email": "x@example.test", "password": "12345678aA", "passwordConfirm": "12345678aA"}), Headers: w.Auth(coretest.Admin), ExpectedStatus: 403, ExpectedContent: forbidden},
		{Name: "users: co-members visible without email", Method: http.MethodGet, URL: api + "users/records", Headers: w.Auth(coretest.Alice), ExpectedStatus: 200, ExpectedContent: []string{coretest.Alice, coretest.Carol}, NotExpectedContent: []string{coretest.Bob, coretest.Admin, coretest.Carol + "@"}},
		{Name: "users: trap cannot see other house", Method: http.MethodGet, URL: api + "users/records/" + coretest.Bob, Headers: w.Auth(coretest.Carol), ExpectedStatus: 404, ExpectedContent: forbidden},
		{Name: "users: no self escalation", Method: http.MethodPatch, URL: api + "users/records/" + coretest.Alice, Body: coretest.Body(t, map[string]any{"platform_role": "admin"}), Headers: w.Auth(coretest.Alice), ExpectedStatus: 200, ExpectedContent: []string{`"platform_role":"user"`}, AfterTestFunc: fieldIs("users", coretest.Alice, "platform_role", "user")},
	}
	for _, s := range scenarios {
		s.TestAppFactory = w.App
		s.Test(t)
	}
}

func TestCoreSchema(t *testing.T) {
	w := coretest.NewWorld(t, nil)
	app := w.App(t)
	defer app.Cleanup()

	for _, name := range []string{"households", "memberships", "household_codes", "access_links"} {
		c, err := app.FindCollectionByNameOrId(name)
		if err != nil {
			t.Fatal(err)
		}
		if c.CreateRule != nil || c.UpdateRule != nil || c.DeleteRule != nil {
			t.Errorf("%s: write rules must be null", name)
		}
	}
	for name, hidden := range map[string]string{"household_codes": "code_hash", "access_links": "token_hash"} {
		c, err := app.FindCollectionByNameOrId(name)
		if err != nil {
			t.Fatal(err)
		}
		if c.ListRule != nil || c.ViewRule != nil || c.CreateRule != nil || c.UpdateRule != nil || c.DeleteRule != nil {
			t.Errorf("%s: all rules must be null", name)
		}
		if f := c.Fields.GetByName(hidden); f == nil || !f.GetHidden() {
			t.Errorf("%s.%s must be hidden", name, hidden)
		}
	}
	users, err := app.FindCollectionByNameOrId("users")
	if err != nil {
		t.Fatal(err)
	}
	if users.CreateRule != nil {
		t.Error("users.createRule must be null")
	}

	// platform_role defaults to "user".
	u := core.NewRecord(users)
	u.SetEmail("new@example.test")
	u.SetRandomPassword()
	if err := app.Save(u); err != nil {
		t.Fatal(err)
	}
	if got := u.GetString("platform_role"); got != "user" {
		t.Errorf("platform_role = %q, want user", got)
	}

	// UNIQUE(user, household).
	memberships, err := app.FindCollectionByNameOrId("memberships")
	if err != nil {
		t.Fatal(err)
	}
	m := core.NewRecord(memberships)
	m.Load(map[string]any{"user": coretest.Alice, "household": coretest.HouseA, "role": "member"})
	if err := app.Save(m); err == nil {
		t.Error("duplicate membership must fail")
	}
}
