package board_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tests"

	"github.com/raultrujillo27/home-hub/server/internal/core/coretest"
	"github.com/raultrujillo27/home-hub/server/internal/modules"
	"github.com/raultrujillo27/home-hub/server/internal/modules/board"
)

const (
	notesURL      = "/api/collections/board_notes/records"
	noteAlice     = "notealice000000"
	noteCarol     = "notecarol000000"
	membershipAdm = "mshipadmina0000"
)

func register(app core.App) error { return modules.RegisterAll(app, []modules.Module{board.Module{}}) }

// enable saves an enabled/disabled board row for each house.
func enable(t testing.TB, app core.App, states map[string]bool) {
	for house, on := range states {
		coretest.Save(t, app, "household_modules", "", map[string]any{"household": house, "module_id": "board", "enabled": on})
	}
}

func TestBoardNotesIsolation(t *testing.T) {
	coretest.AssertIsolation(t, coretest.Case{
		Collection: "board_notes",
		Fields:     map[string]any{"author": coretest.Alice, "text": "Hola", "color": "yellow"},
		Setup: func(app core.App) error {
			enable(t, app, map[string]bool{coretest.HouseA: true, coretest.HouseB: true, coretest.HouseC: true})
			return nil
		},
		Register: register,
	})
}

// boardWorld: board enabled in A and C; notes by Alice and Carol in A; the
// platform admin is a plain member of A.
func boardWorld(t *testing.T, enabledInA bool) *coretest.World {
	w := coretest.NewWorld(t, func(app core.App) error {
		enable(t, app, map[string]bool{coretest.HouseA: enabledInA, coretest.HouseC: true})
		coretest.Save(t, app, "memberships", membershipAdm, map[string]any{"user": coretest.Admin, "household": coretest.HouseA, "role": "member"})
		coretest.Save(t, app, "board_notes", noteAlice, map[string]any{"household": coretest.HouseA, "author": coretest.Alice, "text": "De Alice", "color": "yellow"})
		coretest.Save(t, app, "board_notes", noteCarol, map[string]any{"household": coretest.HouseA, "author": coretest.Carol, "text": "De Carol", "color": "blue"})
		return nil
	})
	w.Register = register
	return w
}

func note(fields map[string]any) map[string]any {
	data := map[string]any{"household": coretest.HouseA, "author": coretest.Carol, "text": "Comprar pan", "color": "green"}
	for k, v := range fields {
		data[k] = v
	}
	return data
}

func noteIs(id, field string, want any) func(testing.TB, *tests.TestApp, *http.Response) {
	return func(t testing.TB, app *tests.TestApp, _ *http.Response) {
		t.Helper()
		r, err := app.FindRecordById("board_notes", id)
		if err != nil {
			t.Fatalf("note %s: %v", id, err)
		}
		if got := r.Get(field); got != want {
			t.Fatalf("note %s %s = %v, want %v", id, field, got, want)
		}
	}
}

func notesCount(want int) func(testing.TB, *tests.TestApp, *http.Response) {
	return func(t testing.TB, app *tests.TestApp, _ *http.Response) {
		t.Helper()
		if n, err := app.CountRecords("board_notes"); err != nil || int(n) != want {
			t.Fatalf("notes = %d (%v), want %d", n, err, want)
		}
	}
}

func TestBoardNoteValidation(t *testing.T) {
	w := boardWorld(t, true)
	carol := w.Auth(coretest.Carol)
	post := func(name string, data map[string]any, status int) tests.ApiScenario {
		return tests.ApiScenario{Name: name, Method: http.MethodPost, URL: notesURL, Body: coretest.Body(t, data), Headers: carol, ExpectedStatus: status, AfterTestFunc: notesCount(map[bool]int{true: 3, false: 2}[status == 200])}
	}
	coretest.Run(t, w.App, []tests.ApiScenario{
		post("author must be the caller", note(map[string]any{"author": coretest.Alice}), 400),
		post("author required", note(map[string]any{"author": ""}), 400),
		post("empty text", note(map[string]any{"text": ""}), 400),
		post("blank text", note(map[string]any{"text": "   \n "}), 400),
		post("text too long", note(map[string]any{"text": strings.Repeat("a", 501)}), 400),
		post("color outside palette", note(map[string]any{"color": "red"}), 400),
		post("color required", note(map[string]any{"color": ""}), 400),
		post("500 chars ok", note(map[string]any{"text": strings.Repeat("á", 500)}), 200),
	})
}

func TestBoardNotePermissions(t *testing.T) {
	w := boardWorld(t, true)
	patch := func(name, user, id string, data map[string]any, status int, after func(testing.TB, *tests.TestApp, *http.Response)) tests.ApiScenario {
		return tests.ApiScenario{Name: name, Method: http.MethodPatch, URL: notesURL + "/" + id, Body: coretest.Body(t, data), Headers: w.Auth(user), ExpectedStatus: status, AfterTestFunc: after}
	}
	del := func(name, user, id string, status int, after func(testing.TB, *tests.TestApp, *http.Response)) tests.ApiScenario {
		return tests.ApiScenario{Name: name, Method: http.MethodDelete, URL: notesURL + "/" + id, Headers: w.Auth(user), ExpectedStatus: status, AfterTestFunc: after}
	}
	coretest.Run(t, w.App, []tests.ApiScenario{
		{Name: "member lists notes", Method: http.MethodGet, URL: notesURL + "?sort=-pinned,-created", Headers: w.Auth(coretest.Carol), ExpectedStatus: 200, ExpectedContent: []string{noteAlice, noteCarol}},
		patch("author edits own text", coretest.Alice, noteAlice, map[string]any{"text": "Editada"}, 200, noteIs(noteAlice, "text", "Editada")),
		patch("author changes own color", coretest.Alice, noteAlice, map[string]any{"color": "pink"}, 200, noteIs(noteAlice, "color", "pink")),
		patch("other member cannot edit text", coretest.Carol, noteAlice, map[string]any{"text": "Hackeada"}, 404, noteIs(noteAlice, "text", "De Alice")),
		patch("other member cannot change color", coretest.Carol, noteAlice, map[string]any{"color": "pink"}, 404, noteIs(noteAlice, "color", "yellow")),
		patch("owner cannot edit someone else's text", coretest.Alice, noteCarol, map[string]any{"text": "Editada"}, 404, noteIs(noteCarol, "text", "De Carol")),
		patch("any member pins", coretest.Carol, noteAlice, map[string]any{"pinned": true}, 200, noteIs(noteAlice, "pinned", true)),
		patch("author cannot be changed", coretest.Alice, noteAlice, map[string]any{"author": coretest.Carol}, 404, noteIs(noteAlice, "author", coretest.Alice)),
		patch("cannot move to another own house", coretest.Carol, noteCarol, map[string]any{"household": coretest.HouseC}, 404, noteIs(noteCarol, "household", coretest.HouseA)),
		del("member cannot delete someone else's note", coretest.Carol, noteAlice, 404, notesCount(2)),
		del("author deletes own note", coretest.Carol, noteCarol, 204, notesCount(1)),
		del("household owner deletes any note", coretest.Alice, noteCarol, 204, notesCount(1)),
		del("platform admin (member) deletes any note", coretest.Admin, noteAlice, 204, notesCount(1)),
	})
}

func TestBoardNoteCreatedActivity(t *testing.T) {
	w := boardWorld(t, true)
	app := w.App(t)
	t.Cleanup(app.Cleanup)
	shared := func(testing.TB) *tests.TestApp { return app }
	scenarios := []tests.ApiScenario{
		{Name: "create records note_created", Method: http.MethodPost, URL: notesURL, Body: coretest.Body(t, note(nil)), Headers: w.Auth(coretest.Carol), ExpectedStatus: 200,
			AfterTestFunc: func(t testing.TB, app *tests.TestApp, res *http.Response) {
				rows, err := app.FindAllRecords("activity", dbx.HashExp{"household": coretest.HouseA, "module_id": "board", "action": "note_created"})
				if err != nil || len(rows) != 1 {
					t.Fatalf("note_created events = %d (%v), want 1", len(rows), err)
				}
				r := rows[0]
				note, err := app.FindFirstRecordByFilter("board_notes", "text = 'Comprar pan'")
				if err != nil {
					t.Fatal(err)
				}
				if r.GetString("actor") != coretest.Carol || r.GetString("ref_collection") != "board_notes" || r.GetString("ref_id") != note.Id || r.GetString("summary") == "" {
					t.Fatalf("unexpected event %v", r.FieldsData())
				}
			}},
		{Name: "failed create records nothing", Method: http.MethodPost, URL: notesURL, Body: coretest.Body(t, note(map[string]any{"color": "red"})), Headers: w.Auth(coretest.Carol), ExpectedStatus: 400,
			AfterTestFunc: func(t testing.TB, app *tests.TestApp, _ *http.Response) {
				if n, err := app.CountRecords("activity"); err != nil || n != 1 {
					t.Fatalf("activity = %d (%v), want 1", n, err)
				}
			}},
		{Name: "feed shows the event to members", Method: http.MethodGet, URL: "/api/collections/activity/records", Headers: w.Auth(coretest.Alice), ExpectedStatus: 200, ExpectedContent: []string{`"action":"note_created"`, `"module_id":"board"`}},
	}
	for i := range scenarios {
		scenarios[i].TestAppFactory, scenarios[i].DisableTestAppCleanup = shared, true
	}
	coretest.Run(t, nil, scenarios)
}

func TestBoardDisabledBlocksNotes(t *testing.T) {
	w := boardWorld(t, false)
	coretest.Run(t, w.App, []tests.ApiScenario{
		{Name: "list hides", Method: http.MethodGet, URL: notesURL, Headers: w.Auth(coretest.Alice), ExpectedStatus: 200, ExpectedContent: []string{`"totalItems":0`}},
		{Name: "view", Method: http.MethodGet, URL: notesURL + "/" + noteAlice, Headers: w.Auth(coretest.Alice), ExpectedStatus: 404},
		{Name: "create", Method: http.MethodPost, URL: notesURL, Body: coretest.Body(t, note(nil)), Headers: w.Auth(coretest.Carol), ExpectedStatus: 400, AfterTestFunc: notesCount(2)},
		{Name: "pin", Method: http.MethodPatch, URL: notesURL + "/" + noteAlice, Body: coretest.Body(t, map[string]any{"pinned": true}), Headers: w.Auth(coretest.Alice), ExpectedStatus: 404, AfterTestFunc: noteIs(noteAlice, "pinned", false)},
		{Name: "delete", Method: http.MethodDelete, URL: notesURL + "/" + noteAlice, Headers: w.Auth(coretest.Alice), ExpectedStatus: 404, AfterTestFunc: notesCount(2)},
	})
}

func TestBoardModule(t *testing.T) {
	m := board.Module{}
	if m.ID() != "board" || len(m.Dependencies()) != 0 {
		t.Fatalf("board module = %q %v", m.ID(), m.Dependencies())
	}
}
