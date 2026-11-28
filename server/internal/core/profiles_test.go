package core_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tests"

	"github.com/raultrujillo27/home-hub/server/internal/core/coretest"
)

func householdURL(house string) string { return householdsURL + "/" + house }

func profileURL(house string) string { return householdURL(house) + "/profile" }

const (
	usersList = "/api/collections/users/records"
	usersAPI  = usersList + "/"
)

// fieldIs asserts the stored value of a record field.
func fieldIs(collection, id, field, want string) func(testing.TB, *tests.TestApp, *http.Response) {
	return func(t testing.TB, app *tests.TestApp, _ *http.Response) {
		t.Helper()
		r, err := app.FindRecordById(collection, id)
		if err != nil {
			t.Fatalf("%s/%s: %v", collection, id, err)
		}
		if got := r.GetString(field); got != want {
			t.Fatalf("%s/%s.%s = %q, want %q", collection, id, field, got, want)
		}
	}
}

func boolIs(collection, id, field string, want bool) func(testing.TB, *tests.TestApp, *http.Response) {
	return func(t testing.TB, app *tests.TestApp, _ *http.Response) {
		t.Helper()
		r, err := app.FindRecordById(collection, id)
		if err != nil {
			t.Fatalf("%s/%s: %v", collection, id, err)
		}
		if got := r.GetBool(field); got != want {
			t.Fatalf("%s/%s.%s = %v, want %v", collection, id, field, got, want)
		}
	}
}

func TestUpdateHousehold(t *testing.T) {
	w := coretest.NewWorld(t, nil)
	valid := map[string]any{"name": " Casa Azul ", "icon": "🏡", "timezone": "America/Mexico_City", "currency": "mxn"}
	body := func(d map[string]any) *strings.Reader { return coretest.Body(t, d) }
	unchangedA := checks(fieldIs("households", coretest.HouseA, "name", coretest.HouseA), fieldIs("households", coretest.HouseA, "timezone", "Europe/Madrid"), fieldIs("households", coretest.HouseA, "currency", "EUR"))
	unchangedB := fieldIs("households", coretest.HouseB, "name", coretest.HouseB)
	run(t, w, []tests.ApiScenario{
		{Name: "anonymous", Method: http.MethodPatch, URL: householdURL(coretest.HouseA), Body: body(valid), ExpectedStatus: 401, ExpectedContent: []string{`"data":{}`}, AfterTestFunc: unchangedA},
		{Name: "member (not owner)", Method: http.MethodPatch, URL: householdURL(coretest.HouseA), Body: body(valid), Headers: w.Auth(coretest.Carol), ExpectedStatus: 403, ExpectedContent: []string{notAllowed}, AfterTestFunc: unchangedA},
		{Name: "owner of another house", Method: http.MethodPatch, URL: householdURL(coretest.HouseA), Body: body(valid), Headers: w.Auth(coretest.Bob), ExpectedStatus: 403, ExpectedContent: []string{notAllowed}, AfterTestFunc: unchangedA},
		{Name: "trap: owner of C, member of A, edits B", Method: http.MethodPatch, URL: householdURL(coretest.HouseB), Body: body(valid), Headers: w.Auth(coretest.Carol), ExpectedStatus: 403, ExpectedContent: []string{notAllowed}, AfterTestFunc: unchangedB},
		{Name: "non-admin: unknown house", Method: http.MethodPatch, URL: householdURL(noHouse), Body: body(valid), Headers: w.Auth(coretest.Alice), ExpectedStatus: 403, ExpectedContent: []string{notAllowed}},
		{Name: "admin: unknown house", Method: http.MethodPatch, URL: householdURL(noHouse), Body: body(valid), Headers: w.Auth(coretest.Admin), ExpectedStatus: 404, ExpectedContent: []string{`"data":{}`}},
		{
			Name: "owner edits", Method: http.MethodPatch, URL: householdURL(coretest.HouseA), Body: body(valid), Headers: w.Auth(coretest.Alice),
			ExpectedStatus:  200,
			ExpectedContent: []string{`"name":"Casa Azul"`, `"timezone":"America/Mexico_City"`, `"currency":"MXN"`},
			AfterTestFunc:   checks(fieldIs("households", coretest.HouseA, "name", "Casa Azul"), fieldIs("households", coretest.HouseA, "icon", "🏡"), fieldIs("households", coretest.HouseA, "currency", "MXN"), unchangedB),
		},
		{
			Name: "admin edits without membership", Method: http.MethodPatch, URL: householdURL(coretest.HouseB), Body: body(map[string]any{"name": "Casa B2"}), Headers: w.Auth(coretest.Admin),
			ExpectedStatus: 200, ExpectedContent: []string{`"name":"Casa B2"`},
			AfterTestFunc: checks(fieldIs("households", coretest.HouseB, "name", "Casa B2"), fieldIs("households", coretest.HouseB, "timezone", "Europe/Madrid"), countIs("memberships", 4)),
		},
		{
			Name: "partial: only timezone", Method: http.MethodPatch, URL: householdURL(coretest.HouseA), Body: body(map[string]any{"timezone": "UTC"}), Headers: w.Auth(coretest.Alice),
			ExpectedStatus: 200, ExpectedContent: []string{`"timezone":"UTC"`}, AfterTestFunc: checks(fieldIs("households", coretest.HouseA, "timezone", "UTC"), fieldIs("households", coretest.HouseA, "name", coretest.HouseA)),
		},
		{
			Name: "ignores created_by", Method: http.MethodPatch, URL: householdURL(coretest.HouseA), Body: body(map[string]any{"created_by": coretest.Alice}), Headers: w.Auth(coretest.Alice),
			ExpectedStatus: 200, ExpectedContent: []string{`"created_by":""`}, AfterTestFunc: fieldIs("households", coretest.HouseA, "created_by", ""),
		},
		{Name: "unknown timezone", Method: http.MethodPatch, URL: householdURL(coretest.HouseA), Body: body(map[string]any{"timezone": "Mars/Olympus"}), Headers: w.Auth(coretest.Alice), ExpectedStatus: 400, ExpectedContent: []string{"zona horaria"}, AfterTestFunc: unchangedA},
		{Name: "Local timezone", Method: http.MethodPatch, URL: householdURL(coretest.HouseA), Body: body(map[string]any{"timezone": "Local"}), Headers: w.Auth(coretest.Alice), ExpectedStatus: 400, ExpectedContent: []string{"zona horaria"}, AfterTestFunc: unchangedA},
		{Name: "empty timezone", Method: http.MethodPatch, URL: householdURL(coretest.HouseA), Body: body(map[string]any{"timezone": ""}), Headers: w.Auth(coretest.Alice), ExpectedStatus: 400, ExpectedContent: []string{"zona horaria"}, AfterTestFunc: unchangedA},
		{Name: "unknown currency", Method: http.MethodPatch, URL: householdURL(coretest.HouseA), Body: body(map[string]any{"currency": "XYZ"}), Headers: w.Auth(coretest.Alice), ExpectedStatus: 400, ExpectedContent: []string{"moneda"}, AfterTestFunc: unchangedA},
		{Name: "malformed currency", Method: http.MethodPatch, URL: householdURL(coretest.HouseA), Body: body(map[string]any{"currency": "EURO"}), Headers: w.Auth(coretest.Admin), ExpectedStatus: 400, ExpectedContent: []string{"moneda"}, AfterTestFunc: unchangedA},
		{Name: "empty name", Method: http.MethodPatch, URL: householdURL(coretest.HouseA), Body: body(map[string]any{"name": " "}), Headers: w.Auth(coretest.Alice), ExpectedStatus: 400, ExpectedContent: []string{"nombre"}, AfterTestFunc: unchangedA},
		{Name: "icon too long", Method: http.MethodPatch, URL: householdURL(coretest.HouseA), Body: body(map[string]any{"icon": strings.Repeat("x", 33)}), Headers: w.Auth(coretest.Alice), ExpectedStatus: 400, ExpectedContent: []string{"icono"}, AfterTestFunc: unchangedA},
		{Name: "malformed body", Method: http.MethodPatch, URL: householdURL(coretest.HouseA), Body: strings.NewReader(`{"name":`), Headers: w.Auth(coretest.Alice), ExpectedStatus: 400, ExpectedContent: []string{`"data":{}`}, AfterTestFunc: unchangedA},
	})
}

func TestUpdateMemberProfile(t *testing.T) {
	w := coretest.NewWorld(t, nil)
	valid := map[string]any{"nickname": " Caro ", "relation": "Hermana", "color": "#1A2b3C"}
	body := func(d map[string]any) *strings.Reader { return coretest.Body(t, d) }
	carolA := func(field, want string) func(testing.TB, *tests.TestApp, *http.Response) {
		return fieldIs("memberships", coretest.MembershipCarolA, field, want)
	}
	untouched := checks(carolA("nickname", ""), carolA("color", ""), fieldIs("memberships", coretest.MembershipAliceA, "nickname", ""))
	notMember := "No eres miembro de esta casa"
	run(t, w, []tests.ApiScenario{
		{Name: "anonymous", Method: http.MethodPatch, URL: profileURL(coretest.HouseA), Body: body(valid), ExpectedStatus: 401, ExpectedContent: []string{`"data":{}`}, AfterTestFunc: untouched},
		{Name: "other house member", Method: http.MethodPatch, URL: profileURL(coretest.HouseA), Body: body(valid), Headers: w.Auth(coretest.Bob), ExpectedStatus: 403, ExpectedContent: []string{notMember}, AfterTestFunc: checks(untouched, countIs("memberships", 4))},
		{Name: "trap: Carol on B", Method: http.MethodPatch, URL: profileURL(coretest.HouseB), Body: body(valid), Headers: w.Auth(coretest.Carol), ExpectedStatus: 403, ExpectedContent: []string{notMember}, AfterTestFunc: checks(fieldIs("memberships", coretest.MembershipBobB, "nickname", ""), countIs("memberships", 4))},
		{Name: "admin without membership", Method: http.MethodPatch, URL: profileURL(coretest.HouseA), Body: body(valid), Headers: w.Auth(coretest.Admin), ExpectedStatus: 403, ExpectedContent: []string{notMember}, AfterTestFunc: checks(untouched, countIs("memberships", 4))},
		{Name: "unknown house", Method: http.MethodPatch, URL: profileURL(noHouse), Body: body(valid), Headers: w.Auth(coretest.Alice), ExpectedStatus: 403, ExpectedContent: []string{notMember}},
		{
			Name: "member edits own profile", Method: http.MethodPatch, URL: profileURL(coretest.HouseA), Body: body(valid), Headers: w.Auth(coretest.Carol),
			ExpectedStatus:  200,
			ExpectedContent: []string{`"id":"` + coretest.MembershipCarolA + `"`, `"nickname":"Caro"`, `"relation":"Hermana"`, `"color":"#1A2b3C"`},
			AfterTestFunc: checks(carolA("nickname", "Caro"), carolA("relation", "Hermana"), carolA("color", "#1A2b3C"),
				fieldIs("memberships", coretest.MembershipCarolC, "nickname", ""), fieldIs("memberships", coretest.MembershipAliceA, "nickname", "")),
		},
		{
			Name: "body cannot change role, user or household", Method: http.MethodPatch, URL: profileURL(coretest.HouseA), Headers: w.Auth(coretest.Carol),
			Body:           body(map[string]any{"nickname": "C", "role": "owner", "user": coretest.Alice, "household": coretest.HouseB}),
			ExpectedStatus: 200, ExpectedContent: []string{`"nickname":"C"`},
			AfterTestFunc: checks(carolA("nickname", "C"), carolA("role", "member"), carolA("user", coretest.Carol), carolA("household", coretest.HouseA),
				fieldIs("memberships", coretest.MembershipAliceA, "nickname", "")),
		},
		{
			Name: "partial: only color, empty clears", Method: http.MethodPatch, URL: profileURL(coretest.HouseA), Body: body(map[string]any{"color": ""}), Headers: w.Auth(coretest.Alice),
			ExpectedStatus: 200, ExpectedContent: []string{`"color":""`}, AfterTestFunc: checks(fieldIs("memberships", coretest.MembershipAliceA, "color", ""), fieldIs("memberships", coretest.MembershipAliceA, "role", "owner")),
		},
		{Name: "color name", Method: http.MethodPatch, URL: profileURL(coretest.HouseA), Body: body(map[string]any{"color": "red"}), Headers: w.Auth(coretest.Carol), ExpectedStatus: 400, ExpectedContent: []string{"color"}, AfterTestFunc: untouched},
		{Name: "short hex color", Method: http.MethodPatch, URL: profileURL(coretest.HouseA), Body: body(map[string]any{"color": "#12345"}), Headers: w.Auth(coretest.Carol), ExpectedStatus: 400, ExpectedContent: []string{"color"}, AfterTestFunc: untouched},
		{Name: "nickname too long", Method: http.MethodPatch, URL: profileURL(coretest.HouseA), Body: body(map[string]any{"nickname": strings.Repeat("x", 51)}), Headers: w.Auth(coretest.Carol), ExpectedStatus: 400, ExpectedContent: []string{"apodo"}, AfterTestFunc: untouched},
		{Name: "nickname with control characters", Method: http.MethodPatch, URL: profileURL(coretest.HouseA), Body: body(map[string]any{"nickname": "a\nb"}), Headers: w.Auth(coretest.Carol), ExpectedStatus: 400, ExpectedContent: []string{"apodo"}, AfterTestFunc: untouched},
		{Name: "relation too long", Method: http.MethodPatch, URL: profileURL(coretest.HouseA), Body: body(map[string]any{"relation": strings.Repeat("x", 51)}), Headers: w.Auth(coretest.Carol), ExpectedStatus: 400, ExpectedContent: []string{"relación"}, AfterTestFunc: untouched},
		// The collection API stays closed: nobody edits another member's profile.
		{Name: "collection api: co-member edits another's profile", Method: http.MethodPatch, URL: "/api/collections/memberships/records/" + coretest.MembershipAliceA, Body: body(map[string]any{"nickname": "x"}), Headers: w.Auth(coretest.Carol), ExpectedStatus: 403, ExpectedContent: []string{`"data":{}`}, AfterTestFunc: untouched},
		{Name: "collection api: own profile", Method: http.MethodPatch, URL: "/api/collections/memberships/records/" + coretest.MembershipCarolA, Body: body(map[string]any{"nickname": "x"}), Headers: w.Auth(coretest.Carol), ExpectedStatus: 403, ExpectedContent: []string{`"data":{}`}, AfterTestFunc: untouched},
	})
}

// seedProfiles gives Carol a private global profile.
func seedProfiles(app core.App) error {
	carol, err := app.FindRecordById("users", coretest.Carol)
	if err != nil {
		return err
	}
	carol.Set("birthday", "1990-05-17 00:00:00.000Z")
	carol.Set("allergies", []string{"cacahuete"})
	carol.Set("dislikes", []string{"coliflor"})
	return app.Save(carol)
}

func TestUserProfileUpdate(t *testing.T) {
	w := coretest.NewWorld(t, seedProfiles)
	body := func(d map[string]any) *strings.Reader { return coretest.Body(t, d) }
	alice := func(field, want string) func(testing.TB, *tests.TestApp, *http.Response) {
		return fieldIs("users", coretest.Alice, field, want)
	}
	carolUntouched := checks(fieldIs("users", coretest.Carol, "name", coretest.Carol), fieldIs("users", coretest.Carol, "allergies", `["cacahuete"]`))
	profile := map[string]any{"name": " Alicia ", "birthday": "1985-02-03 00:00:00.000Z", "allergies": []string{" gluten ", "lactosa"}, "dislikes": []string{"pimiento"}}
	run(t, w, []tests.ApiScenario{
		{
			Name: "self edits profile", Method: http.MethodPatch, URL: usersAPI + coretest.Alice, Body: body(profile), Headers: w.Auth(coretest.Alice),
			ExpectedStatus:  200,
			ExpectedContent: []string{`"name":"Alicia"`, `"allergies":["gluten","lactosa"]`, `"dislikes":["pimiento"]`, `"birthday":"1985-02-03`},
			AfterTestFunc:   checks(alice("name", "Alicia"), alice("allergies", `["gluten","lactosa"]`)),
		},
		{Name: "self clears lists", Method: http.MethodPatch, URL: usersAPI + coretest.Alice, Body: body(map[string]any{"allergies": []string{}, "dislikes": nil}), Headers: w.Auth(coretest.Alice), ExpectedStatus: 200, ExpectedContent: []string{`"allergies":[]`, `"dislikes":[]`}},
		{Name: "self: platform_role ignored", Method: http.MethodPatch, URL: usersAPI + coretest.Alice, Body: body(map[string]any{"platform_role": "admin"}), Headers: w.Auth(coretest.Alice), ExpectedStatus: 200, ExpectedContent: []string{`"platform_role":"user"`}, AfterTestFunc: alice("platform_role", "user")},
		{Name: "self: email rejected", Method: http.MethodPatch, URL: usersAPI + coretest.Alice, Body: body(map[string]any{"email": "new@example.test"}), Headers: w.Auth(coretest.Alice), ExpectedStatus: 404, ExpectedContent: []string{`"data":{}`}, AfterTestFunc: alice("email", coretest.Alice+"@example.test")},
		{Name: "self: verified rejected", Method: http.MethodPatch, URL: usersAPI + coretest.Alice, Body: body(map[string]any{"verified": true}), Headers: w.Auth(coretest.Alice), ExpectedStatus: 404, ExpectedContent: []string{`"data":{}`}, AfterTestFunc: boolIs("users", coretest.Alice, "verified", false)},
		{Name: "self: emailVisibility rejected", Method: http.MethodPatch, URL: usersAPI + coretest.Alice, Body: body(map[string]any{"emailVisibility": true}), Headers: w.Auth(coretest.Alice), ExpectedStatus: 404, ExpectedContent: []string{`"data":{}`}, AfterTestFunc: boolIs("users", coretest.Alice, "emailVisibility", false)},
		{Name: "self: password rejected", Method: http.MethodPatch, URL: usersAPI + coretest.Alice, Body: body(map[string]any{"password": "12345678aA", "passwordConfirm": "12345678aA", "oldPassword": "x"}), Headers: w.Auth(coretest.Alice), ExpectedStatus: 404, ExpectedContent: []string{`"data":{}`}},
		{Name: "self: avatar rejected", Method: http.MethodPatch, URL: usersAPI + coretest.Alice, Body: body(map[string]any{"avatar": ""}), Headers: w.Auth(coretest.Alice), ExpectedStatus: 404, ExpectedContent: []string{`"data":{}`}},
		{Name: "self: empty name", Method: http.MethodPatch, URL: usersAPI + coretest.Alice, Body: body(map[string]any{"name": "  "}), Headers: w.Auth(coretest.Alice), ExpectedStatus: 400, ExpectedContent: []string{"nombre"}, AfterTestFunc: alice("name", coretest.Alice)},
		{Name: "self: allergies not a list", Method: http.MethodPatch, URL: usersAPI + coretest.Alice, Body: body(map[string]any{"allergies": map[string]any{"a": 1}}), Headers: w.Auth(coretest.Alice), ExpectedStatus: 400, ExpectedContent: []string{"alergias"}},
		{Name: "self: dislike too long", Method: http.MethodPatch, URL: usersAPI + coretest.Alice, Body: body(map[string]any{"dislikes": []string{strings.Repeat("x", 51)}}), Headers: w.Auth(coretest.Alice), ExpectedStatus: 400, ExpectedContent: []string{"no me gusta"}},
		{Name: "self: too many allergies", Method: http.MethodPatch, URL: usersAPI + coretest.Alice, Body: body(map[string]any{"allergies": make([]string, 31)}), Headers: w.Auth(coretest.Alice), ExpectedStatus: 400, ExpectedContent: []string{"alergias"}},
		{Name: "co-member edits another", Method: http.MethodPatch, URL: usersAPI + coretest.Carol, Body: body(map[string]any{"name": "x", "allergies": []string{}}), Headers: w.Auth(coretest.Alice), ExpectedStatus: 404, ExpectedContent: []string{`"data":{}`}, AfterTestFunc: carolUntouched},
		{Name: "other house edits", Method: http.MethodPatch, URL: usersAPI + coretest.Carol, Body: body(map[string]any{"name": "x"}), Headers: w.Auth(coretest.Bob), ExpectedStatus: 404, ExpectedContent: []string{`"data":{}`}, AfterTestFunc: carolUntouched},
		{Name: "admin edits another", Method: http.MethodPatch, URL: usersAPI + coretest.Carol, Body: body(map[string]any{"name": "x"}), Headers: w.Auth(coretest.Admin), ExpectedStatus: 404, ExpectedContent: []string{`"data":{}`}, AfterTestFunc: carolUntouched},
		{Name: "anonymous edits", Method: http.MethodPatch, URL: usersAPI + coretest.Carol, Body: body(map[string]any{"name": "x"}), ExpectedStatus: 404, ExpectedContent: []string{`"data":{}`}, AfterTestFunc: carolUntouched},
		{Name: "self delete", Method: http.MethodDelete, URL: usersAPI + coretest.Alice, Headers: w.Auth(coretest.Alice), ExpectedStatus: 403, ExpectedContent: []string{`"data":{}`}, AfterTestFunc: userExists(coretest.Alice)},
		{Name: "other house delete", Method: http.MethodDelete, URL: usersAPI + coretest.Carol, Headers: w.Auth(coretest.Bob), ExpectedStatus: 403, ExpectedContent: []string{`"data":{}`}, AfterTestFunc: userExists(coretest.Carol)},
	})
}

func TestUserProfileVisibility(t *testing.T) {
	w := coretest.NewWorld(t, seedProfiles)
	private := []string{"cacahuete", "coliflor", "1990-05-17"}
	run(t, w, []tests.ApiScenario{
		{Name: "co-member sees private profile but not role nor email", Method: http.MethodGet, URL: usersAPI + coretest.Carol, Headers: w.Auth(coretest.Alice), ExpectedStatus: 200, ExpectedContent: private, NotExpectedContent: []string{"platform_role", coretest.Carol + "@"}},
		{Name: "co-member list hides roles", Method: http.MethodGet, URL: usersList, Headers: w.Auth(coretest.Carol), ExpectedStatus: 200, ExpectedContent: []string{coretest.Alice, `"platform_role":"user"`}, NotExpectedContent: []string{coretest.Bob, coretest.Admin}},
		{Name: "co-member cannot filter by role", Method: http.MethodGet, URL: usersList + "?filter=" + `platform_role%3D%22user%22`, Headers: w.Auth(coretest.Carol), NotExpectedContent: []string{coretest.Alice}, ExpectedStatus: 400},
		{Name: "self sees own role", Method: http.MethodGet, URL: usersAPI + coretest.Carol, Headers: w.Auth(coretest.Carol), ExpectedStatus: 200, ExpectedContent: append([]string{`"platform_role":"user"`}, private...)},
		{Name: "admin sees own role", Method: http.MethodGet, URL: usersAPI + coretest.Admin, Headers: w.Auth(coretest.Admin), ExpectedStatus: 200, ExpectedContent: []string{`"platform_role":"admin"`}},
		{Name: "auth refresh returns own role", Method: http.MethodPost, URL: "/api/collections/users/auth-refresh", Headers: w.Auth(coretest.Admin), ExpectedStatus: 200, ExpectedContent: []string{`"platform_role":"admin"`}},
		{Name: "other house cannot view", Method: http.MethodGet, URL: usersAPI + coretest.Carol, Headers: w.Auth(coretest.Bob), ExpectedStatus: 404, ExpectedContent: []string{`"data":{}`}},
		{Name: "other house list", Method: http.MethodGet, URL: usersList, Headers: w.Auth(coretest.Bob), ExpectedStatus: 200, ExpectedContent: []string{coretest.Bob}, NotExpectedContent: append([]string{coretest.Carol, coretest.Alice}, private...)},
		{Name: "admin without membership cannot view", Method: http.MethodGet, URL: usersAPI + coretest.Carol, Headers: w.Auth(coretest.Admin), ExpectedStatus: 404, ExpectedContent: []string{`"data":{}`}},
		{Name: "admin list sees only self", Method: http.MethodGet, URL: usersList, Headers: w.Auth(coretest.Admin), ExpectedStatus: 200, ExpectedContent: []string{`"totalItems":1`}, NotExpectedContent: private},
		{Name: "anonymous list", Method: http.MethodGet, URL: usersList, ExpectedStatus: 200, ExpectedContent: []string{`"totalItems":0`}},
	})
}

func TestProfileSchema(t *testing.T) {
	w := coretest.NewWorld(t, nil)
	app := w.App(t)
	defer app.Cleanup()
	users, err := app.FindCollectionByNameOrId("users")
	if err != nil {
		t.Fatal(err)
	}
	if f := users.Fields.GetByName("platform_role"); f == nil || !f.GetHidden() {
		t.Error("users.platform_role must be hidden")
	}
	if users.UpdateRule == nil || !strings.HasPrefix(*users.UpdateRule, "id = @request.auth.id") {
		t.Errorf("users.updateRule must be limited to the user themself, got %v", users.UpdateRule)
	}
	if users.CreateRule != nil || users.DeleteRule != nil || users.ManageRule != nil {
		t.Error("users create/delete/manage rules must stay null")
	}
}
