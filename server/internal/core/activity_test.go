package core_test

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tests"

	hubcore "github.com/raultrujillo27/home-hub/server/internal/core"
	"github.com/raultrujillo27/home-hub/server/internal/core/activity"
	"github.com/raultrujillo27/home-hub/server/internal/core/coretest"
)

const activityURL = "/api/collections/activity/records"

func TestHouseholdModulesIsolation(t *testing.T) {
	coretest.AssertIsolation(t, coretest.Case{
		Collection: "household_modules",
		Fields:     map[string]any{"module_id": "board", "enabled": true},
		ReadOnly:   true,
	})
}

func TestActivityIsolation(t *testing.T) {
	coretest.AssertIsolation(t, coretest.Case{
		Collection: "activity",
		Fields:     map[string]any{"action": "test_event", "summary": "x", "actor": coretest.Alice},
		ReadOnly:   true,
	})
}

func TestModuleCollectionsSchema(t *testing.T) {
	w := coretest.NewWorld(t, nil)
	app := w.App(t)
	defer app.Cleanup()
	for _, name := range []string{"household_modules", "activity"} {
		c, err := app.FindCollectionByNameOrId(name)
		if err != nil {
			t.Fatal(err)
		}
		if c.CreateRule != nil || c.UpdateRule != nil || c.DeleteRule != nil {
			t.Errorf("%s: write rules must be null", name)
		}
		if c.ListRule == nil || c.ViewRule == nil || *c.ListRule == "" {
			t.Errorf("%s: read rules must be set and not public", name)
		}
		f, ok := c.Fields.GetByName("household").(*core.RelationField)
		if !ok || !f.Required || !f.CascadeDelete {
			t.Errorf("%s.household must be a required relation with cascadeDelete", name)
		}
	}
	// UNIQUE(household, module_id).
	coretest.Save(t, app, "household_modules", "", map[string]any{"household": coretest.HouseA, "module_id": "board", "enabled": true})
	c, err := app.FindCollectionByNameOrId("household_modules")
	if err != nil {
		t.Fatal(err)
	}
	dup := core.NewRecord(c)
	dup.Load(map[string]any{"household": coretest.HouseA, "module_id": "board"})
	if err := app.Save(dup); err == nil {
		t.Error("duplicate household_modules row must fail")
	}
}

// activityWorld seeds: a core event, an event of the enabled module "board",
// one of the disabled module "notes" and one of "lost" (no row) in house A,
// and an event in house B.
func activityWorld(t *testing.T) *coretest.World {
	return coretest.NewWorld(t, func(app core.App) error {
		coretest.Save(t, app, "household_modules", "", map[string]any{"household": coretest.HouseA, "module_id": "board", "enabled": true})
		coretest.Save(t, app, "household_modules", "", map[string]any{"household": coretest.HouseA, "module_id": "notes", "enabled": false})
		// "notes" is enabled in B: must not make A's "notes" events visible.
		coretest.Save(t, app, "household_modules", "", map[string]any{"household": coretest.HouseB, "module_id": "notes", "enabled": true})
		for id, ev := range map[string][2]string{
			"actcore00000000": {coretest.HouseA, ""},
			"actboard0000000": {coretest.HouseA, "board"},
			"actnotes0000000": {coretest.HouseA, "notes"},
			"actlost00000000": {coretest.HouseA, "lost"},
			"actbnotes000000": {coretest.HouseB, "notes"},
		} {
			coretest.Save(t, app, "activity", id, map[string]any{"household": ev[0], "module_id": ev[1], "action": "test_event"})
		}
		return nil
	})
}

func TestActivityVisibility(t *testing.T) {
	w := activityWorld(t)
	scenarios := []tests.ApiScenario{
		{Name: "member sees core and enabled-module events only", Method: http.MethodGet, URL: activityURL, Headers: w.Auth(coretest.Carol), ExpectedStatus: 200,
			ExpectedContent:    []string{"actcore00000000", "actboard0000000"},
			NotExpectedContent: []string{"actnotes0000000", "actlost00000000", "actbnotes000000"}},
		{Name: "disabled module event not viewable", Method: http.MethodGet, URL: activityURL + "/actnotes0000000", Headers: w.Auth(coretest.Alice), ExpectedStatus: 404, ExpectedContent: []string{`"data":{}`}},
		{Name: "other house sees its own enabled module", Method: http.MethodGet, URL: activityURL, Headers: w.Auth(coretest.Bob), ExpectedStatus: 200,
			ExpectedContent: []string{"actbnotes000000"}, NotExpectedContent: []string{"actcore00000000", "actnotes0000000"}},
		{Name: "re-enabled module shows its history again", Method: http.MethodGet, URL: activityURL + "/actnotes0000000", Headers: w.Auth(coretest.Alice), ExpectedStatus: 200, ExpectedContent: []string{"actnotes0000000"},
			BeforeTestFunc: func(t testing.TB, app *tests.TestApp, _ *core.ServeEvent) {
				r, err := app.FindFirstRecordByFilter("household_modules", "household = {:h} && module_id = 'notes'", dbx.Params{"h": coretest.HouseA})
				if err != nil {
					t.Fatal(err)
				}
				r.Set("enabled", true)
				if err := app.Save(r); err != nil {
					t.Fatal(err)
				}
			}},
	}
	for _, s := range scenarios {
		s.TestAppFactory = w.App
		s.Test(t)
	}
}

func TestActivityRecord(t *testing.T) {
	w := coretest.NewWorld(t, nil)
	app := w.App(t)
	defer app.Cleanup()

	before := time.Now().UTC().Add(-time.Second)
	long := strings.Repeat("ñ", 300)
	if err := activity.Record(app, coretest.HouseA, coretest.Alice, "", "test_event", activity.Ref{Collection: "users", ID: coretest.Carol}, long); err != nil {
		t.Fatal(err)
	}
	r, err := app.FindFirstRecordByFilter("activity", "household = {:h}", dbx.Params{"h": coretest.HouseA})
	if err != nil {
		t.Fatal(err)
	}
	if r.GetString("actor") != coretest.Alice || r.GetString("action") != "test_event" || r.GetString("ref_collection") != "users" || r.GetString("ref_id") != coretest.Carol {
		t.Fatalf("unexpected record %v", r.FieldsData())
	}
	if n := len([]rune(r.GetString("summary"))); n != activity.MaxSummary {
		t.Fatalf("summary runes = %d, want %d (truncated)", n, activity.MaxSummary)
	}
	created := r.GetDateTime("created").Time()
	if created.Location() != time.UTC || created.Before(before) {
		t.Fatalf("created = %v, want UTC and recent", created)
	}

	// System events (no actor) are allowed.
	if err := activity.Record(app, coretest.HouseA, "", "board", "test_event", activity.Ref{}, "ok"); err != nil {
		t.Fatal(err)
	}

	for name, call := range map[string]func() error{
		"no household": func() error { return activity.Record(app, "", coretest.Alice, "", "test_event", activity.Ref{}, "x") },
		"bad action": func() error {
			return activity.Record(app, coretest.HouseA, coretest.Alice, "", "Bad Action", activity.Ref{}, "x")
		},
		"bad module": func() error {
			return activity.Record(app, coretest.HouseA, coretest.Alice, "Bad_ID", "test_event", activity.Ref{}, "x")
		},
		"unknown house": func() error {
			return activity.Record(app, "nohouse00000000", coretest.Alice, "", "test_event", activity.Ref{}, "x")
		},
		"control in sum": func() error {
			return activity.Record(app, coretest.HouseA, coretest.Alice, "", "test_event", activity.Ref{}, "a\x00b")
		},
	} {
		if err := call(); err == nil {
			t.Errorf("%s: expected error", name)
		}
	}
}

func TestActivityListOrderedAndPaginated(t *testing.T) {
	w := coretest.NewWorld(t, func(app core.App) error {
		for i := range 5 {
			if err := activity.Record(app, coretest.HouseA, coretest.Alice, "", "test_event", activity.Ref{}, fmt.Sprintf("evento-%d", i)); err != nil {
				return err
			}
			time.Sleep(5 * time.Millisecond) // distinct created timestamps (ms precision)
		}
		return activity.Record(app, coretest.HouseB, coretest.Bob, "", "test_event", activity.Ref{}, "evento-b")
	})
	url := activityURL + "?filter=" + "household%3D%22" + coretest.HouseA + "%22&sort=-created&perPage=2"
	scenarios := []tests.ApiScenario{
		{Name: "page 1 newest first", Method: http.MethodGet, URL: url + "&page=1", Headers: w.Auth(coretest.Alice), ExpectedStatus: 200,
			ExpectedContent:    []string{`"totalItems":5`, `"totalPages":3`, `"summary":"evento-4"`, `"summary":"evento-3"`},
			NotExpectedContent: []string{"evento-2", "evento-b"},
			AfterTestFunc: func(t testing.TB, _ *tests.TestApp, res *http.Response) {
				body := readBody(t, res)
				if strings.Index(body, "evento-4") > strings.Index(body, "evento-3") {
					t.Fatalf("not sorted newest first: %s", body)
				}
			}},
		{Name: "page 3", Method: http.MethodGet, URL: url + "&page=3", Headers: w.Auth(coretest.Alice), ExpectedStatus: 200, ExpectedContent: []string{`"summary":"evento-0"`}, NotExpectedContent: []string{"evento-1", "evento-b"}},
		{Name: "other house filter returns nothing", Method: http.MethodGet, URL: url + "&page=1", Headers: w.Auth(coretest.Bob), ExpectedStatus: 200, ExpectedContent: []string{`"totalItems":0`}},
	}
	for _, s := range scenarios {
		s.TestAppFactory = w.App
		s.Test(t)
	}
}

// activityIs checks that house A has exactly one core event with this action.
func activityIs(action, actor, refID string) func(testing.TB, *tests.TestApp, *http.Response) {
	return func(t testing.TB, app *tests.TestApp, _ *http.Response) {
		t.Helper()
		rows, err := app.FindAllRecords("activity", dbx.HashExp{"household": coretest.HouseA, "action": action})
		if err != nil {
			t.Fatal(err)
		}
		if len(rows) != 1 {
			t.Fatalf("%s events = %d, want 1", action, len(rows))
		}
		r := rows[0]
		if r.GetString("module_id") != "" || r.GetString("actor") != actor || r.GetString("ref_collection") != "users" || (refID != "" && r.GetString("ref_id") != refID) {
			t.Fatalf("unexpected %s event %v", action, r.FieldsData())
		}
	}
}

func TestMemberEventsRecorded(t *testing.T) {
	w := coretest.NewWorld(t, nil)
	coretest.Run(t, w.App, []tests.ApiScenario{
		{Name: "add member records member_added", Method: http.MethodPost, URL: membersURL(coretest.HouseA), Body: coretest.Body(t, map[string]any{"email": "nuevo@example.test", "name": "Nuevo"}), Headers: w.Auth(coretest.Alice), ExpectedStatus: 200,
			ExpectedContent: []string{`"emailSent":true`}, AfterTestFunc: activityIs("member_added", coretest.Alice, "")},
		{Name: "remove member records member_removed", Method: http.MethodDelete, URL: memberURL(coretest.HouseA, coretest.Carol), Headers: w.Auth(coretest.Alice), ExpectedStatus: 204,
			AfterTestFunc: activityIs("member_removed", coretest.Alice, coretest.Carol)},
		{Name: "failed add records nothing", Method: http.MethodPost, URL: membersURL(coretest.HouseA), Body: coretest.Body(t, map[string]any{"email": coretest.Carol + "@example.test", "name": "Carol"}), Headers: w.Auth(coretest.Alice), ExpectedStatus: 400,
			AfterTestFunc: countIs("activity", 0)},
	})
}

func TestAdminAddMemberRecordsActorlessEvent(t *testing.T) {
	w := coretest.NewWorld(t, nil)
	coretest.Run(t, w.App, []tests.ApiScenario{
		{Name: "platform admin (not a member) add records no actor and a self-contained sentence", Method: http.MethodPost, URL: membersURL(coretest.HouseA), Body: coretest.Body(t, map[string]any{"email": "nuevo@example.test", "name": "Nuevo"}), Headers: w.Auth(coretest.Admin), ExpectedStatus: 200,
			AfterTestFunc: func(t testing.TB, app *tests.TestApp, _ *http.Response) {
				t.Helper()
				rows, err := app.FindAllRecords("activity", dbx.HashExp{"household": coretest.HouseA, "action": "member_added"})
				if err != nil || len(rows) != 1 {
					t.Fatalf("member_added events = %d, err %v", len(rows), err)
				}
				if got := rows[0].GetString("actor"); got != "" {
					t.Fatalf("actor = %q, want empty", got)
				}
				if got, want := rows[0].GetString("summary"), "El administrador ha añadido a Nuevo a la casa"; got != want {
					t.Fatalf("summary = %q, want %q", got, want)
				}
			}},
	})
}

func TestLeavingRecordsMemberRemoved(t *testing.T) {
	w := coretest.NewWorld(t, nil)
	app := w.App(t)
	defer app.Cleanup()
	house, err := app.FindRecordById("households", coretest.HouseA)
	if err != nil {
		t.Fatal(err)
	}
	carol, err := app.FindRecordById("users", coretest.Carol)
	if err != nil {
		t.Fatal(err)
	}
	if err := hubcore.RemoveMember(app, house, carol, coretest.Carol); err != nil {
		t.Fatal(err)
	}
	r, err := app.FindFirstRecordByFilter("activity", "household = {:h} && action = 'member_removed'", dbx.Params{"h": coretest.HouseA})
	if err != nil {
		t.Fatal(err)
	}
	if r.GetString("actor") != coretest.Carol || r.GetString("ref_id") != coretest.Carol || r.GetString("summary") != "Ha salido de la casa" {
		t.Fatalf("unexpected event %v", r.FieldsData())
	}
}
