package chores_test

import (
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"

	"github.com/raultrujillo27/home-hub/server/internal/core/coretest"
	"github.com/raultrujillo27/home-hub/server/internal/modules/chores"
)

// setDue writes due_on straight to the database (e.g. a day in the past).
func (a *api) setDue(id string, d chores.Day) {
	a.t.Helper()
	r := a.record("chores_tasks", id)
	r.Set("due_on", stored(a.t, d))
	if err := a.app.SaveNoValidate(r); err != nil {
		a.t.Fatal(err)
	}
}

func (ag agendaFull) dated(task string) []string {
	var days []string
	for _, it := range ag.Items {
		if it.Task == task {
			days = append(days, it.Day)
		}
	}
	return days
}

// #173: a task done once may have a day (today … a year ahead); without one
// it stays undated. Never by turns.
func TestDatedOnceCreate(t *testing.T) {
	w := choresWorld(t, true)
	a := newAPI(t, w)
	d := today(t)

	r := a.create(coretest.Alice, map[string]any{"repeat": "once", "due_on": d.AddDays(3).String(), "done": true})
	if r.Repeat != "once" || r.DueOn != stored(t, d.AddDays(3)) || r.Done {
		t.Fatalf("dated once: %+v", r)
	}
	// The 12:00 local the web sends is kept as that day.
	if r := a.create(coretest.Alice, map[string]any{"repeat": "once", "due_on": stored(t, d)}); r.DueOn != stored(t, d) {
		t.Fatalf("dated once today: %+v", r)
	}
	if r := a.create(coretest.Alice, map[string]any{"repeat": "once"}); r.DueOn != "" {
		t.Fatalf("undated once: %+v", r)
	}

	before := a.count("chores_tasks", nil)
	cases := []struct {
		name   string
		fields map[string]any
		msg    string
	}{
		{"past", map[string]any{"repeat": "once", "due_on": d.AddDays(-1).String()}, "La fecha no puede ser anterior a hoy."},
		{"too far", map[string]any{"repeat": "once", "due_on": d.AddDays(chores.MaxFirstDays + 1).String()}, "La fecha no puede ser dentro de más de un año."},
		{"turns", map[string]any{"repeat": "once", "due_on": d.String(), "assign_mode": "rotation", "rotation": []string{coretest.Alice}}, "Las tareas de una vez no pueden ir por turnos."},
	}
	for _, c := range cases {
		status, out := a.do(http.MethodPost, tasksURL, coretest.Alice, newTask(c.fields))
		if status != 400 || !strings.Contains(out, c.msg) {
			t.Errorf("%s: %d %s", c.name, status, out)
		}
	}
	if a.count("chores_tasks", nil) != before {
		t.Fatal("a task was created")
	}
}

// #173: editing a task done once sets, moves or removes its day; an edit
// without due_on keeps it (the web before #173 sends none).
func TestDatedOnceEdit(t *testing.T) {
	w := choresWorld(t, true)
	a := newAPI(t, w)
	d := today(t)
	patch := func(id string, body map[string]any) (int, string) {
		return a.do(http.MethodPatch, tasksURL+"/"+id, coretest.Alice, body)
	}
	r := a.create(coretest.Alice, map[string]any{"repeat": "once"})

	if status, out := patch(r.ID, map[string]any{"due_on": d.AddDays(2).String()}); status != 200 {
		t.Fatalf("set day: %d %s", status, out)
	}
	if got, due := a.task(r.ID); got.GetDateTime("due_on").IsZero() || due != d.AddDays(2) {
		t.Fatalf("set day: due %s", due)
	}
	if status, out := patch(r.ID, map[string]any{"title": "Tender la ropa"}); status != 200 {
		t.Fatalf("edit title: %d %s", status, out)
	}
	if _, due := a.task(r.ID); due != d.AddDays(2) {
		t.Fatalf("edit without due_on moved the day to %s", due)
	}
	for name, body := range map[string]map[string]any{
		"past":     {"due_on": d.AddDays(-1).String()},
		"too far":  {"due_on": d.AddDays(chores.MaxFirstDays + 1).String()},
		"by turns": {"assign_mode": "rotation", "rotation": []string{coretest.Alice}},
	} {
		if status, out := patch(r.ID, body); status != 400 {
			t.Errorf("%s: %d %s", name, status, out)
		}
	}
	if _, due := a.task(r.ID); due != d.AddDays(2) {
		t.Fatalf("rejected edit moved the day to %s", due)
	}
	// An overdue day sent back unchanged is kept.
	a.setDue(r.ID, d.AddDays(-2))
	if status, out := patch(r.ID, map[string]any{"title": "Otra", "due_on": stored(t, d.AddDays(-2))}); status != 200 {
		t.Fatalf("keep overdue day: %d %s", status, out)
	}
	if _, due := a.task(r.ID); due != d.AddDays(-2) {
		t.Fatalf("overdue day changed to %s", due)
	}
	// Removing the day.
	if status, out := patch(r.ID, map[string]any{"due_on": ""}); status != 200 {
		t.Fatalf("remove day: %d %s", status, out)
	}
	if got, _ := a.task(r.ID); !got.GetDateTime("due_on").IsZero() {
		t.Fatal("day not removed")
	}
	// Repeating → once with a day keeps that day; without one, undated (D7).
	if status, out := patch(taskFixA, map[string]any{"repeat": "once", "due_on": d.AddDays(1).String()}); status != 200 {
		t.Fatalf("repeating to dated once: %d %s", status, out)
	}
	if got, due := a.task(taskFixA); got.GetString("repeat") != "once" || due != d.AddDays(1) {
		t.Fatalf("repeating to dated once: due %s", due)
	}
	if status, out := patch(taskRotA, map[string]any{"repeat": "once", "assign_mode": "anyone"}); status != 200 {
		t.Fatalf("repeating to once: %d %s", status, out)
	}
	if got, _ := a.task(taskRotA); !got.GetDateTime("due_on").IsZero() {
		t.Fatal("repeating to once kept the repeating day")
	}
	// Dated once → every 3 days: starts today, as an undated one.
	if status, out := patch(taskFixA, map[string]any{"repeat": "every_days", "interval_days": 3}); status != 200 {
		t.Fatalf("to every 3 days: %d %s", status, out)
	}
	if _, due := a.task(taskFixA); due != d {
		t.Fatalf("to every 3 days: due %s", due)
	}
}

// #173: a pending dated once task is in the agenda on its day (overdue once
// past it, like a repeating vez), only once, never in the undated block nor
// once done; it is due today in the morning summary.
func TestDatedOnceAgenda(t *testing.T) {
	w := choresWorld(t, true)
	a := newAPI(t, w)
	d := today(t)
	r := a.create(coretest.Alice, map[string]any{"repeat": "once", "due_on": d.AddDays(2).String(), "assign_mode": "fixed", "assignees": []string{coretest.Carol}})

	status, out := a.do(http.MethodGet, routeURL(coretest.HouseA, "/agenda?to="+d.AddDays(30).String()), coretest.Alice, nil)
	if status != 200 {
		t.Fatalf("agenda: %d %s", status, out)
	}
	var ag agendaFull
	a.mustJSON(out, &ag)
	if days := ag.dated(r.ID); !slices.Equal(days, []string{d.AddDays(2).String()}) || slices.Contains(ag.undatedIDs(), r.ID) {
		t.Fatalf("dated once in agenda: %v, undated %v", days, ag.undatedIDs())
	}
	for _, it := range ag.Items {
		if it.Task == r.ID && (!it.Pending || !slices.Equal(it.Assignees, []string{coretest.Carol})) {
			t.Fatalf("item: %+v", it)
		}
	}

	// Overdue: listed today with its day, and due today.
	a.setDue(r.ID, d.AddDays(-3))
	items, err := chores.BuildAgenda(a.app, coretest.HouseA, "", "", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, it := range items.Items {
		if it.Task == r.ID {
			found = true
			if it.Day != d.AddDays(-3).String() || !it.Pending || !it.Overdue {
				t.Fatalf("overdue item: %+v", it)
			}
		}
	}
	if !found {
		t.Fatal("overdue dated once not in agenda")
	}
	due, err := chores.DueToday(a.app, coretest.HouseA, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(due, func(it chores.AgendaItem) bool { return it.Task == r.ID && it.Overdue }) {
		t.Fatal("overdue dated once not due today")
	}
	undated, err := chores.PendingUndated(a.app, coretest.HouseA)
	if err != nil {
		t.Fatal(err)
	}
	if slices.ContainsFunc(undated, func(it chores.UndatedItem) bool { return it.Task == r.ID }) {
		t.Fatal("dated once in the undated list")
	}

	// Done: gone from the agenda.
	if status, out := a.mark(coretest.HouseA, r.ID, "done", coretest.Carol, d.AddDays(-3), nil); status != 200 {
		t.Fatalf("done: %d %s", status, out)
	}
	if ag := a.agenda(coretest.Alice); ag.hasDated(r.ID) || slices.Contains(ag.undatedIDs(), r.ID) {
		t.Fatal("done dated once still listed")
	}
}

// #173: done marks it done (keeping its day) and undo restores day and
// state; it can be postponed (up to a year from today) but not skipped.
func TestDatedOnceActions(t *testing.T) {
	w := choresWorld(t, true)
	a := newAPI(t, w)
	d := today(t)
	r := a.create(coretest.Alice, map[string]any{"repeat": "once", "due_on": d.String(), "assign_mode": "fixed", "assignees": []string{coretest.Alice}})

	if status, out := a.mark(coretest.HouseA, r.ID, "skip", coretest.Alice, d, nil); status != 400 || !strings.Contains(out, "Las tareas de una vez no se pueden saltar") {
		t.Fatalf("skip: %d %s", status, out)
	}
	// A client that thinks it undated, or another day, is stale.
	if status, out := a.markUndated(r.ID, "done", coretest.Alice); status != 409 {
		t.Fatalf("done without day: %d %s", status, out)
	}
	if status, out := a.mark(coretest.HouseA, r.ID, "done", coretest.Alice, d.AddDays(1), nil); status != 409 {
		t.Fatalf("done other day: %d %s", status, out)
	}

	// Postpone: default the next day; a chosen day up to a year ahead.
	if status, out := a.mark(coretest.HouseA, r.ID, "postpone", coretest.Alice, d, nil); status != 200 {
		t.Fatalf("postpone: %d %s", status, out)
	}
	if got, due := a.task(r.ID); due != d.AddDays(1) || got.GetBool("done") {
		t.Fatalf("postpone: due %s", due)
	}
	to := d.AddDays(20)
	if status, out := a.mark(coretest.HouseA, r.ID, "postpone", coretest.Alice, d.AddDays(1), map[string]any{"to": to.String()}); status != 200 {
		t.Fatalf("postpone to: %d %s", status, out)
	}
	for name, day := range map[string]chores.Day{"same day": to, "too far": d.AddDays(chores.MaxFirstDays + 1)} {
		if status, out := a.mark(coretest.HouseA, r.ID, "postpone", coretest.Alice, to, map[string]any{"to": day.String()}); status != 400 {
			t.Errorf("postpone %s: %d %s", name, status, out)
		}
	}
	if n := a.count("chores_completions", dbx.HashExp{"task": r.ID}); n != 0 {
		t.Fatalf("postpone wrote %d entries", n)
	}

	status, out := a.mark(coretest.HouseA, r.ID, "done", coretest.Carol, to, nil)
	if status != 200 {
		t.Fatalf("done: %d %s", status, out)
	}
	var res struct {
		Task       taskJSON `json:"task"`
		Completion struct {
			ID    string `json:"id"`
			Kind  string `json:"kind"`
			DueOn string `json:"due_on"`
		} `json:"completion"`
	}
	a.mustJSON(out, &res)
	if !res.Task.Done || res.Task.DueOn != stored(t, to) || res.Completion.Kind != "done" || res.Completion.DueOn != stored(t, to) {
		t.Fatalf("after done: %+v", res)
	}
	if status, out := a.mark(coretest.HouseA, r.ID, "done", coretest.Alice, to, nil); status != 409 {
		t.Fatalf("second done: %d %s", status, out)
	}
	if status, out := a.mark(coretest.HouseA, r.ID, "postpone", coretest.Alice, to, nil); status != 409 {
		t.Fatalf("postpone done: %d %s", status, out)
	}

	status, out = a.do(http.MethodPost, routeURL(coretest.HouseA, "/tasks/"+r.ID+"/undo"), coretest.Alice, map[string]any{"completion": res.Completion.ID})
	if status != 200 {
		t.Fatalf("undo: %d %s", status, out)
	}
	if got, due := a.task(r.ID); got.GetBool("done") || due != to || a.count("chores_completions", dbx.HashExp{"task": r.ID}) != 0 {
		t.Fatalf("after undo: done=%v due=%s", got.GetBool("done"), due)
	}
	ag, err := chores.BuildAgenda(a.app, coretest.HouseA, "", d.AddDays(30).String(), time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(ag.Items, func(it chores.AgendaItem) bool { return it.Task == r.ID && it.Day == to.String() && it.Pending }) {
		t.Fatal("undo did not bring it back to the agenda")
	}
}

// #159 + #173: FirstDay with RepeatOnce is the day of the task.
func TestServiceDatedOnce(t *testing.T) {
	w := choresWorld(t, true)
	a := newAPI(t, w)
	svc := chores.NewService()
	d := today(t)
	ids, err := svc.CreateTasks(a.app, chores.CreateTasksInput{HouseholdID: coretest.HouseA, ActorID: coretest.Carol, Tasks: []chores.NewTask{
		{Title: "Tender la ropa", Repeat: chores.RepeatOnce, AssignMode: chores.AssignAnyone, FirstDay: d.AddDays(1).String()},
		{Title: "Ordenar", Repeat: chores.RepeatOnce, AssignMode: chores.AssignAnyone},
	}})
	if err != nil {
		t.Fatal(err)
	}
	ref := a.create(coretest.Carol, map[string]any{"title": "Tender la ropa", "icon": "", "repeat": "once", "interval_days": 0, "due_on": d.AddDays(1).String()})
	got, want := a.record("chores_tasks", ids[0]), a.record("chores_tasks", ref.ID)
	for _, f := range taskFields {
		if g, w := got.GetString(f), want.GetString(f); g != w {
			t.Errorf("field %s = %q, by hand %q", f, g, w)
		}
	}
	if _, due := a.task(ids[0]); due != d.AddDays(1) {
		t.Fatalf("dated once: due %s", due)
	}
	if got, _ := a.task(ids[1]); !got.GetDateTime("due_on").IsZero() {
		t.Fatal("undated once got a day")
	}

	for _, c := range []struct {
		task chores.NewTask
		msg  string
	}{
		{chores.NewTask{Title: "X", Repeat: chores.RepeatOnce, AssignMode: chores.AssignAnyone, FirstDay: d.AddDays(-1).String()}, "Tarea 1: La fecha no puede ser anterior a hoy."},
		{chores.NewTask{Title: "X", Repeat: chores.RepeatOnce, AssignMode: chores.AssignAnyone, FirstDay: d.AddDays(chores.MaxFirstDays + 1).String()}, "Tarea 1: La fecha no puede ser dentro de más de un año."},
		{chores.NewTask{Title: "X", Repeat: chores.RepeatOnce, AssignMode: chores.AssignAnyone, FirstDay: "mañana"}, "Tarea 1: La fecha no es válida."},
	} {
		in := chores.CreateTasksInput{HouseholdID: coretest.HouseA, ActorID: coretest.Alice, Tasks: []chores.NewTask{c.task}}
		if status, msg := apiErr(svc.ValidateTasks(a.app, in)); status != 400 || msg != c.msg {
			t.Errorf("ValidateTasks = %d %q, want %q", status, msg, c.msg)
		}
	}
}

// Isolation matrix for a dated once task.
func TestChoresDatedOnceTasksIsolation(t *testing.T) {
	due := stored(t, today(t).AddDays(1))
	coretest.AssertIsolation(t, coretest.Case{
		Collection: "chores_tasks",
		Fields: map[string]any{
			"title": "Tender", "repeat": "once", "due_on": due, "assign_mode": "anyone",
		},
		Setup: func(app core.App) error {
			enableAll(t, app)
			return nil
		},
		Register: register,
	})
}
