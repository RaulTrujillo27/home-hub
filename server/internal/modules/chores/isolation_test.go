package chores_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"

	"github.com/raultrujillo27/home-hub/server/internal/core/coretest"
)

const fixtureTask = "taskfixture0000"

func enableAll(t testing.TB, app core.App) {
	enable(t, app, map[string]bool{coretest.HouseA: true, coretest.HouseB: true, coretest.HouseC: true})
}

func TestChoresTasksIsolation(t *testing.T) {
	coretest.AssertIsolation(t, coretest.Case{
		Collection: "chores_tasks",
		Fields: map[string]any{
			"title": "Barrer", "repeat": "every_days", "interval_days": 1, "assign_mode": "anyone",
		},
		Setup: func(app core.App) error {
			enableAll(t, app)
			// The seed app has no hooks: give the seeded records a due day.
			app.OnRecordCreate("chores_tasks").BindFunc(func(e *core.RecordEvent) error {
				e.Record.Set("due_on", stored(t, today(t)))
				return e.Next()
			})
			return nil
		},
		Register: register,
	})
}

// History is read-only through the records API, for everyone.
func TestChoresCompletionsIsolation(t *testing.T) {
	coretest.AssertIsolation(t, coretest.Case{
		Collection: "chores_completions",
		Fields: map[string]any{
			"task": fixtureTask, "task_title": "Barrer", "kind": "done", "done_by": coretest.Alice,
			"due_on": "2026-11-30 11:00:00.000Z", "done_at": "2026-11-30 18:00:00.000Z",
		},
		Setup: func(app core.App) error {
			enableAll(t, app)
			coretest.Save(t, app, "chores_tasks", fixtureTask, map[string]any{
				"household": coretest.HouseA, "title": "Barrer", "repeat": "every_days", "interval_days": 1,
				"assign_mode": "anyone", "due_on": "2026-11-30 11:00:00.000Z",
			})
			return nil
		},
		Register: register,
		ReadOnly: true,
	})
}

// Module disabled in A: nothing is readable or writable (generic API and
// /api/m), and the data is back intact after re-enabling.
func TestChoresDisabledBlocksEverything(t *testing.T) {
	w := choresWorld(t, false)
	a := newAPI(t, w)
	alice := coretest.Alice
	// One completion in A, saved directly.
	coretest.Save(t, a.app, "chores_completions", "complaa00000000", map[string]any{
		"household": coretest.HouseA, "task": taskRotA, "task_title": "Sacar la basura", "kind": "done",
		"done_by": alice, "due_on": stored(t, today(t)), "done_at": "2026-11-30 18:00:00.000Z",
	})

	for _, url := range []string{tasksURL, completionsURL} {
		if status, body := a.do(http.MethodGet, url, alice, nil); status != 200 || !strings.Contains(body, `"totalItems":0`) {
			t.Fatalf("list %s while disabled: %d %s", url, status, body)
		}
	}
	if status, _ := a.do(http.MethodGet, tasksURL+"/"+taskRotA, alice, nil); status != 404 {
		t.Fatalf("view task while disabled: %d", status)
	}
	if status, _ := a.do(http.MethodGet, completionsURL+"/complaa00000000", alice, nil); status != 404 {
		t.Fatalf("view completion while disabled: %d", status)
	}
	if status, _ := a.do(http.MethodPost, tasksURL, alice, newTask(nil)); status != 400 {
		t.Fatalf("create task while disabled: %d", status)
	}
	if status, _ := a.do(http.MethodPatch, tasksURL+"/"+taskRotA, alice, map[string]any{"title": "X"}); status != 404 {
		t.Fatalf("update task while disabled: %d", status)
	}
	if status, _ := a.do(http.MethodDelete, tasksURL+"/"+taskRotA, alice, nil); status != 404 {
		t.Fatalf("delete task while disabled: %d", status)
	}
	notEnabled := "Este módulo no está activado en esta casa"
	d := today(t).String()
	for _, r := range []struct {
		method, url string
		body        any
	}{
		{http.MethodGet, routeURL(coretest.HouseA, "/agenda"), nil},
		{http.MethodPost, routeURL(coretest.HouseA, "/tasks/"+taskRotA+"/done"), map[string]any{"due_on": d}},
		{http.MethodPost, routeURL(coretest.HouseA, "/tasks/"+taskRotA+"/skip"), map[string]any{"due_on": d}},
		{http.MethodPost, routeURL(coretest.HouseA, "/tasks/"+taskRotA+"/postpone"), map[string]any{"due_on": d}},
		{http.MethodPost, routeURL(coretest.HouseA, "/tasks/"+taskRotA+"/undo"), map[string]any{"completion": "complaa00000000"}},
	} {
		status, body := a.do(r.method, r.url, alice, r.body)
		if status != 403 || !strings.Contains(body, notEnabled) {
			t.Fatalf("%s %s while disabled: %d %s", r.method, r.url, status, body)
		}
	}
	if a.count("chores_tasks", dbx.HashExp{"household": coretest.HouseA}) != 3 || a.count("chores_completions", nil) != 1 {
		t.Fatal("data changed while disabled")
	}
	if _, due := a.task(taskRotA); due != today(t) {
		t.Fatalf("due changed while disabled: %s", due)
	}

	if status, body := a.do(http.MethodPut, "/api/hub/households/"+coretest.HouseA+"/modules/chores", alice, map[string]any{"enabled": true}); status != 200 {
		t.Fatalf("re-enable: %d %s", status, body)
	}
	if status, body := a.do(http.MethodGet, tasksURL+"/"+taskRotA, alice, nil); status != 200 || !strings.Contains(body, "Sacar la basura") {
		t.Fatalf("task after re-enable: %d %s", status, body)
	}
	if status, body := a.do(http.MethodGet, completionsURL, alice, nil); status != 200 || !strings.Contains(body, `"totalItems":1`) {
		t.Fatalf("history after re-enable: %d %s", status, body)
	}
}

func TestChoresRoutesAuth(t *testing.T) {
	w := choresWorld(t, true)
	a := newAPI(t, w)
	noAccess := "No tienes acceso a esta casa"
	d := today(t).String()
	routes := []struct {
		method, rest string
		body         any
	}{
		{http.MethodGet, "/agenda", nil},
		{http.MethodPost, "/tasks/" + taskB + "/done", map[string]any{"due_on": d}},
		{http.MethodPost, "/tasks/" + taskB + "/skip", map[string]any{"due_on": d}},
		{http.MethodPost, "/tasks/" + taskB + "/postpone", map[string]any{"due_on": d}},
		{http.MethodPost, "/tasks/" + taskB + "/undo", map[string]any{"completion": "x"}},
	}
	for _, r := range routes {
		if status, _ := a.do(r.method, routeURL(coretest.HouseB, r.rest), "", r.body); status != 401 {
			t.Fatalf("anonymous %s %s: %d", r.method, r.rest, status)
		}
		for _, user := range []string{coretest.Alice, coretest.Carol, coretest.Admin} {
			status, body := a.do(r.method, routeURL(coretest.HouseB, r.rest), user, r.body)
			if status != 403 || !strings.Contains(body, noAccess) {
				t.Fatalf("%s on B %s %s: %d %s", user, r.method, r.rest, status, body)
			}
		}
		// A task of another house through one's own house: 404.
		if r.method == http.MethodPost {
			if status, body := a.do(r.method, routeURL(coretest.HouseA, r.rest), coretest.Alice, r.body); status != 404 {
				t.Fatalf("B's task via A %s: %d %s", r.rest, status, body)
			}
		}
	}
	if a.count("chores_completions", nil) != 0 {
		t.Fatal("history changed")
	}
	if _, due := a.task(taskB); due != today(t) {
		t.Fatalf("B's task moved to %s", due)
	}
}

// The agenda only includes the household of the route.
func TestAgendaOnlyOwnHouse(t *testing.T) {
	w := choresWorld(t, true)
	a := newAPI(t, w)
	status, body := a.do(http.MethodGet, routeURL(coretest.HouseA, "/agenda"), coretest.Carol, nil)
	if status != 200 || !strings.Contains(body, taskRotA) || strings.Contains(body, taskB) || strings.Contains(body, "Secreto de B") || strings.Contains(body, coretest.Bob) {
		t.Fatalf("agenda A: %d %s", status, body)
	}
	status, body = a.do(http.MethodGet, routeURL(coretest.HouseB, "/agenda"), coretest.Bob, nil)
	if status != 200 || !strings.Contains(body, taskB) || strings.Contains(body, taskRotA) || strings.Contains(body, "Sacar la basura") {
		t.Fatalf("agenda B: %d %s", status, body)
	}
}
