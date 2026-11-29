package core_test

import (
	"net/http"
	"testing"

	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tests"

	"github.com/raultrujillo27/home-hub/server/internal/core/coretest"
)

const soleOwnerMessage = "Eres el único propietario de la casa: nombra a otro propietario antes de salir"

// leftEvent checks that house has exactly one member_removed event by user
// about themselves with the "left" summary.
func leftEvent(house, user string) func(testing.TB, *tests.TestApp, *http.Response) {
	return func(t testing.TB, app *tests.TestApp, _ *http.Response) {
		t.Helper()
		rows, err := app.FindAllRecords("activity", dbx.HashExp{"household": house, "action": "member_removed"})
		if err != nil {
			t.Fatal(err)
		}
		if len(rows) != 1 {
			t.Fatalf("member_removed events = %d, want 1", len(rows))
		}
		r := rows[0]
		if r.GetString("actor") != user || r.GetString("ref_collection") != "users" || r.GetString("ref_id") != user ||
			r.GetString("module_id") != "" || r.GetString("summary") != "Ha salido de la casa" {
			t.Fatalf("unexpected event %v", r.FieldsData())
		}
	}
}

// TestMemberLeavesHousehold covers #53: any member may leave a household
// through DELETE …/members/{their own id}, except its sole owner.
func TestMemberLeavesHousehold(t *testing.T) {
	// Bob is also a plain member of A, so a member can try to remove another member.
	w := coretest.NewWorld(t, func(app core.App) error {
		c, err := app.FindCollectionByNameOrId("memberships")
		if err != nil {
			return err
		}
		m := core.NewRecord(c)
		m.Load(map[string]any{"user": coretest.Bob, "household": coretest.HouseA, "role": "member"})
		return app.Save(m)
	})
	bobA := membershipRole(coretest.HouseA, coretest.Bob, "member")
	run(t, w, []tests.ApiScenario{
		{Name: "member leaves", Method: http.MethodDelete, URL: memberURL(coretest.HouseA, coretest.Carol), Headers: w.Auth(coretest.Carol), ExpectedStatus: 204,
			AfterTestFunc: checks(membershipRole(coretest.HouseA, coretest.Carol, ""), membershipRole(coretest.HouseC, coretest.Carol, "owner"), userExists(coretest.Carol), leftEvent(coretest.HouseA, coretest.Carol))},
		{Name: "sole owner cannot leave", Method: http.MethodDelete, URL: memberURL(coretest.HouseA, coretest.Alice), Headers: w.Auth(coretest.Alice), ExpectedStatus: 400,
			ExpectedContent: []string{soleOwnerMessage}, AfterTestFunc: checks(membershipRole(coretest.HouseA, coretest.Alice, "owner"), countIs("activity", 0))},
		{Name: "sole owner of C (member of A) cannot leave C", Method: http.MethodDelete, URL: memberURL(coretest.HouseC, coretest.Carol), Headers: w.Auth(coretest.Carol), ExpectedStatus: 400,
			ExpectedContent: []string{soleOwnerMessage}, AfterTestFunc: membershipRole(coretest.HouseC, coretest.Carol, "owner")},
		{Name: "member cannot remove another member", Method: http.MethodDelete, URL: memberURL(coretest.HouseA, coretest.Bob), Headers: w.Auth(coretest.Carol), ExpectedStatus: 403,
			ExpectedContent: []string{notAllowed}, AfterTestFunc: checks(bobA, countIs("activity", 0))},
		{Name: "member cannot remove the owner", Method: http.MethodDelete, URL: memberURL(coretest.HouseA, coretest.Alice), Headers: w.Auth(coretest.Bob), ExpectedStatus: 403,
			ExpectedContent: []string{notAllowed}, AfterTestFunc: membershipRole(coretest.HouseA, coretest.Alice, "owner")},
		// Bob owns B; Alice has no membership in B: "leaving" B is denied like any other request.
		{Name: "user of another house leaving it", Method: http.MethodDelete, URL: memberURL(coretest.HouseB, coretest.Alice), Headers: w.Auth(coretest.Alice), ExpectedStatus: 403,
			ExpectedContent: []string{notAllowed}, AfterTestFunc: checks(membershipRole(coretest.HouseB, coretest.Bob, "owner"), countIs("memberships", 5))},
		{Name: "user of another house removing a member", Method: http.MethodDelete, URL: memberURL(coretest.HouseC, coretest.Carol), Headers: w.Auth(coretest.Alice), ExpectedStatus: 403,
			ExpectedContent: []string{notAllowed}, AfterTestFunc: membershipRole(coretest.HouseC, coretest.Carol, "owner")},
		{Name: "leaving a missing house", Method: http.MethodDelete, URL: memberURL(noHouse, coretest.Carol), Headers: w.Auth(coretest.Carol), ExpectedStatus: 403,
			ExpectedContent: []string{notAllowed}},
		{Name: "anonymous", Method: http.MethodDelete, URL: memberURL(coretest.HouseA, coretest.Carol), ExpectedStatus: 401, ExpectedContent: []string{`"data":{}`},
			AfterTestFunc: membershipRole(coretest.HouseA, coretest.Carol, "member")},
	})
}
