package chores_test

import (
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/pocketbase/dbx"

	"github.com/raultrujillo27/home-hub/server/internal/core/coretest"
	"github.com/raultrujillo27/home-hub/server/internal/modules/chores"
)

func weekdayID(d chores.Day) string {
	return [...]string{"sun", "mon", "tue", "wed", "thu", "fri", "sat"}[d.Weekday()]
}

type completionJSON struct {
	ID        string `json:"id"`
	Household string `json:"household"`
	Task      string `json:"task"`
	TaskTitle string `json:"task_title"`
	Kind      string `json:"kind"`
	DoneBy    string `json:"done_by"`
	DueTo     string `json:"due_to"`
	DueOn     string `json:"due_on"`
	DoneAt    string `json:"done_at"`
	PrevDueOn string `json:"prev_due_on"`
	PrevTurn  string `json:"prev_turn"`
}

type markResponse struct {
	Task struct {
		ID    string `json:"id"`
		DueOn string `json:"due_on"`
		Turn  string `json:"turn"`
	} `json:"task"`
	Completion *completionJSON `json:"completion"`
}

// D5: anyone may mark it; the turn advances from whoever had it.
func TestDoneAdvancesTurnFromTurnHolder(t *testing.T) {
	w := choresWorld(t, true)
	a := newAPI(t, w)
	d := today(t)
	before := time.Now().UTC().Add(-time.Second)

	// Alice has the turn, Carol does it.
	status, out := a.mark(coretest.HouseA, taskRotA, "done", coretest.Carol, d, nil)
	if status != 200 {
		t.Fatalf("done: %d %s", status, out)
	}
	var res markResponse
	a.mustJSON(out, &res)
	c := res.Completion
	if c == nil || c.Kind != "done" || c.DoneBy != coretest.Carol || c.DueTo != coretest.Alice || c.Household != coretest.HouseA ||
		c.TaskTitle != "Sacar la basura" || c.DueOn != stored(t, d) || c.PrevDueOn != stored(t, d) || c.PrevTurn != coretest.Alice {
		t.Fatalf("completion: %+v", c)
	}
	doneAt, err := time.Parse("2006-01-02 15:04:05.000Z", c.DoneAt)
	if err != nil || doneAt.Before(before) || doneAt.After(time.Now().UTC().Add(time.Second)) {
		t.Fatalf("done_at %q not now in UTC", c.DoneAt)
	}
	r, due := a.task(taskRotA)
	if due != d.AddDays(1) || r.GetString("turn") != coretest.Carol || res.Task.Turn != coretest.Carol {
		t.Fatalf("after done: due %s turn %s", due, r.GetString("turn"))
	}

	// Alice does Carol's turn: next is Alice again (from Carol).
	if status, out := a.mark(coretest.HouseA, taskRotA, "done", coretest.Alice, d.AddDays(1), nil); status != 200 {
		t.Fatalf("second done: %d %s", status, out)
	}
	r, due = a.task(taskRotA)
	if due != d.AddDays(1) || r.GetString("turn") != coretest.Alice {
		// every 1 day from the day it is done (today): tomorrow again
		t.Fatalf("after second done: due %s turn %s", due, r.GetString("turn"))
	}
	if n := a.count("chores_completions", dbx.HashExp{"task": taskRotA}); n != 2 {
		t.Fatalf("completions = %d", n)
	}
	// Fixed: due_to is the assignee.
	status, out = a.mark(coretest.HouseA, taskFixA, "done", coretest.Alice, d, nil)
	a.mustJSON(out, &res)
	if status != 200 || res.Completion.DueTo != coretest.Carol {
		t.Fatalf("fixed done: %d %s", status, out)
	}
}

// Double tap or two people at once: one entry, 409 to the second.
func TestDoubleMark(t *testing.T) {
	w := choresWorld(t, true)
	a := newAPI(t, w)
	d := today(t)
	if status, out := a.mark(coretest.HouseA, taskRotA, "done", coretest.Alice, d, nil); status != 200 {
		t.Fatalf("first: %d %s", status, out)
	}
	for _, action := range []string{"done", "skip", "postpone"} {
		status, out := a.mark(coretest.HouseA, taskRotA, action, coretest.Carol, d, nil)
		if status != 409 || !strings.Contains(out, "Esta tarea ya estaba hecha") {
			t.Fatalf("second %s: %d %s", action, status, out)
		}
	}
	if n := a.count("chores_completions", nil); n != 1 {
		t.Fatalf("completions = %d", n)
	}
	if _, due := a.task(taskRotA); due != d.AddDays(1) {
		t.Fatalf("due advanced twice: %s", due)
	}

	// Concurrent: two people tap "Hecho" on the same vez.
	var wg sync.WaitGroup
	statuses := make([]int, 4)
	for i := range statuses {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			user := coretest.Alice
			if i%2 == 1 {
				user = coretest.Carol
			}
			statuses[i], _ = a.mark(coretest.HouseA, taskFixA, "done", user, d, nil)
		}(i)
	}
	wg.Wait()
	ok, conflict := 0, 0
	for _, s := range statuses {
		switch s {
		case 200:
			ok++
		case 409:
			conflict++
		}
	}
	if ok != 1 || conflict != len(statuses)-1 {
		t.Fatalf("concurrent statuses %v", statuses)
	}
	if n := a.count("chores_completions", dbx.HashExp{"task": taskFixA}); n != 1 {
		t.Fatalf("concurrent completions = %d", n)
	}
	if _, due := a.task(taskFixA); due != d.AddDays(1) {
		t.Fatalf("concurrent due %s", due)
	}
}

func TestMarkValidation(t *testing.T) {
	w := choresWorld(t, true)
	a := newAPI(t, w)
	for _, body := range []map[string]any{{}, {"due_on": "mañana"}, {"due_on": "2026-02-30"}} {
		status, out := a.do(http.MethodPost, routeURL(coretest.HouseA, "/tasks/"+taskRotA+"/done"), coretest.Alice, body)
		if status != 400 || !strings.Contains(out, "Indica qué vez") {
			t.Errorf("done %v: %d %s", body, status, out)
		}
	}
	if status, _ := a.mark(coretest.HouseA, "nonexistent0000", "done", coretest.Alice, today(t), nil); status != 404 {
		t.Fatalf("unknown task: %d", status)
	}
	// Paused tasks cannot be marked (D12).
	status, out := a.mark(coretest.HouseA, taskPauseA, "done", coretest.Alice, today(t), nil)
	if status != 400 || !strings.Contains(out, "en pausa") {
		t.Fatalf("paused: %d %s", status, out)
	}
	// The full stored datetime is accepted too.
	_, due := a.task(taskRotA)
	status, out = a.do(http.MethodPost, routeURL(coretest.HouseA, "/tasks/"+taskRotA+"/done"), coretest.Alice, map[string]any{"due_on": stored(t, due)})
	if status != 200 {
		t.Fatalf("datetime due_on: %d %s", status, out)
	}
}

// D6: skipping schedules the next one as if done, is recorded as skipped and
// keeps the same person.
func TestSkipKeepsTurn(t *testing.T) {
	w := choresWorld(t, true)
	a := newAPI(t, w)
	d := today(t)
	status, out := a.mark(coretest.HouseA, taskRotA, "skip", coretest.Carol, d, nil)
	var res markResponse
	a.mustJSON(out, &res)
	if status != 200 || res.Completion.Kind != "skipped" || res.Completion.DueTo != coretest.Alice || res.Completion.DoneBy != coretest.Carol {
		t.Fatalf("skip: %d %s", status, out)
	}
	r, due := a.task(taskRotA)
	if due != d.AddDays(1) || r.GetString("turn") != coretest.Alice {
		t.Fatalf("after skip: due %s turn %s", due, r.GetString("turn"))
	}
}

// D6: postponing moves the vez (tomorrow by default, at most up to the next
// one), keeps the person and writes no history.
func TestPostpone(t *testing.T) {
	w := choresWorld(t, true)
	a := newAPI(t, w)
	d := today(t)
	// Weekly task due today: postpone up to today+7.
	status, out := a.do(http.MethodPost, tasksURL, coretest.Alice, newTask(map[string]any{
		"assign_mode": "rotation", "rotation": []string{coretest.Carol, coretest.Alice},
	}))
	var c struct {
		ID string `json:"id"`
	}
	a.mustJSON(out, &c)
	if status != 200 {
		t.Fatalf("create: %d %s", status, out)
	}
	if status, out := a.mark(coretest.HouseA, c.ID, "postpone", coretest.Alice, d, nil); status != 200 {
		t.Fatalf("postpone default: %d %s", status, out)
	}
	r, due := a.task(c.ID)
	if due != d.AddDays(1) || r.GetString("turn") != coretest.Carol {
		t.Fatalf("after postpone: %s %s", due, r.GetString("turn"))
	}
	// At most up to the vez that would follow (every 7 days: d+1+7).
	if status, out := a.mark(coretest.HouseA, c.ID, "postpone", coretest.Alice, d.AddDays(1), map[string]any{"to": d.AddDays(8).String()}); status != 200 {
		t.Fatalf("postpone to next vez: %d %s", status, out)
	}
	for _, to := range []chores.Day{d.AddDays(16), d.AddDays(8), d.AddDays(7), d.AddDays(-1)} {
		status, out := a.mark(coretest.HouseA, c.ID, "postpone", coretest.Alice, d.AddDays(8), map[string]any{"to": to.String()})
		if status != 400 || !strings.Contains(out, "Elige un día") {
			t.Fatalf("postpone to %s: %d %s", to, status, out)
		}
	}
	if status, out := a.mark(coretest.HouseA, c.ID, "postpone", coretest.Alice, d.AddDays(8), map[string]any{"to": "x"}); status != 400 {
		t.Fatalf("postpone to garbage: %d %s", status, out)
	}
	if _, due := a.task(c.ID); due != d.AddDays(8) {
		t.Fatalf("due %s", due)
	}
	if n := a.count("chores_completions", nil); n != 0 {
		t.Fatalf("postpone wrote history: %d", n)
	}
	// An overdue vez can be postponed to today.
	seedOverdue(t, a, taskFixA, 3)
	if status, out := a.mark(coretest.HouseA, taskFixA, "postpone", coretest.Alice, d.AddDays(-3), map[string]any{"to": d.String()}); status != 200 {
		t.Fatalf("overdue to today: %d %s", status, out)
	}
}

// seedOverdue moves a task's due day n days back, directly in the database.
func seedOverdue(t *testing.T, a *api, id string, n int) {
	t.Helper()
	r, _ := a.task(id)
	r.Set("due_on", stored(t, today(t).AddDays(-n)))
	if err := a.app.SaveNoValidate(r); err != nil {
		t.Fatal(err)
	}
}

// D13: undo only the last mark of each task; date and turn come back.
func TestUndo(t *testing.T) {
	w := choresWorld(t, true)
	a := newAPI(t, w)
	d := today(t)
	undo := func(task, completion, user string) (int, string) {
		return a.do(http.MethodPost, routeURL(coretest.HouseA, "/tasks/"+task+"/undo"), user, map[string]any{"completion": completion})
	}
	var first, second markResponse
	_, out := a.mark(coretest.HouseA, taskRotA, "done", coretest.Carol, d, nil)
	a.mustJSON(out, &first)
	_, out = a.mark(coretest.HouseA, taskRotA, "skip", coretest.Alice, d.AddDays(1), nil)
	a.mustJSON(out, &second)

	if status, out := undo(taskRotA, first.Completion.ID, coretest.Alice); status != 409 || !strings.Contains(out, "Solo se puede deshacer la última") {
		t.Fatalf("undo not last: %d %s", status, out)
	}
	if status, out := undo(taskFixA, second.Completion.ID, coretest.Alice); status != 404 {
		t.Fatalf("undo through another task: %d %s", status, out)
	}
	if status, out := undo(taskRotA, "", coretest.Alice); status != 400 {
		t.Fatalf("undo without completion: %d %s", status, out)
	}
	// Any member undoes the last one; then the previous becomes the last.
	if status, out := undo(taskRotA, second.Completion.ID, coretest.Carol); status != 200 {
		t.Fatalf("undo last: %d %s", status, out)
	}
	r, due := a.task(taskRotA)
	if due != d.AddDays(1) || r.GetString("turn") != coretest.Carol {
		t.Fatalf("after undo skip: %s %s", due, r.GetString("turn"))
	}
	if status, out := undo(taskRotA, second.Completion.ID, coretest.Carol); status != 404 {
		t.Fatalf("undo twice: %d %s", status, out)
	}
	if status, out := undo(taskRotA, first.Completion.ID, coretest.Alice); status != 200 {
		t.Fatalf("undo first: %d %s", status, out)
	}
	r, due = a.task(taskRotA)
	if due != d || r.GetString("turn") != coretest.Alice {
		t.Fatalf("after undo done: %s %s", due, r.GetString("turn"))
	}
	if n := a.count("chores_completions", nil); n != 0 {
		t.Fatalf("completions = %d", n)
	}
	// The vez can be marked again after undoing.
	if status, out := a.mark(coretest.HouseA, taskRotA, "done", coretest.Alice, d, nil); status != 200 {
		t.Fatalf("done after undo: %d %s", status, out)
	}
}

// D3: an overdue task is a single pending vez, however late.
func TestOverdueDoesNotAccumulate(t *testing.T) {
	w := choresWorld(t, true)
	a := newAPI(t, w)
	d := today(t)
	seedOverdue(t, a, taskFixA, 3)
	status, out := a.do(http.MethodGet, routeURL(coretest.HouseA, "/agenda?from="+d.String()+"&to="+d.String()), coretest.Alice, nil)
	if status != 200 {
		t.Fatalf("agenda: %d %s", status, out)
	}
	var ag agendaJSON
	a.mustJSON(out, &ag)
	n := 0
	for _, it := range ag.Items {
		if it.Task == taskFixA {
			n++
			if !it.Overdue || !it.Pending || it.Day != d.AddDays(-3).String() || it.Assignee != coretest.Carol {
				t.Fatalf("overdue item: %+v", it)
			}
		}
	}
	if n != 1 {
		t.Fatalf("overdue items = %d, want 1", n)
	}
	if status, out := a.mark(coretest.HouseA, taskFixA, "done", coretest.Alice, d.AddDays(-3), nil); status != 200 {
		t.Fatalf("done overdue: %d %s", status, out)
	}
	if _, due := a.task(taskFixA); due != d.AddDays(1) {
		t.Fatalf("next after overdue: %s", due)
	}
	if n := a.count("chores_completions", dbx.HashExp{"task": taskFixA}); n != 1 {
		t.Fatalf("completions = %d", n)
	}
}

type agendaJSON struct {
	From     string `json:"from"`
	To       string `json:"to"`
	Today    string `json:"today"`
	Timezone string `json:"timezone"`
	Items    []struct {
		Task     string `json:"task"`
		Title    string `json:"title"`
		Icon     string `json:"icon"`
		Day      string `json:"day"`
		Assignee string `json:"assignee"`
		Mode     string `json:"assign_mode"`
		Overdue  bool   `json:"overdue"`
		Pending  bool   `json:"pending"`
	} `json:"items"`
}

// The agenda projects every vez with whose turn it would be; paused tasks
// are left out.
func TestAgendaProjection(t *testing.T) {
	w := choresWorld(t, true)
	a := newAPI(t, w)
	d := today(t)
	status, out := a.do(http.MethodGet, routeURL(coretest.HouseA, "/agenda"), coretest.Alice, nil)
	if status != 200 {
		t.Fatalf("agenda: %d %s", status, out)
	}
	var ag agendaJSON
	a.mustJSON(out, &ag)
	if ag.From != d.String() || ag.To != d.AddDays(6).String() || ag.Today != d.String() || ag.Timezone != "Europe/Madrid" {
		t.Fatalf("defaults: %+v", ag)
	}
	var rot []string
	for _, it := range ag.Items {
		if it.Task == taskPauseA {
			t.Fatal("paused task in agenda")
		}
		if it.Task == taskRotA {
			rot = append(rot, it.Day+"="+it.Assignee)
			if it.Pending != (it.Day == d.String()) || it.Overdue {
				t.Fatalf("pending flag: %+v", it)
			}
		}
	}
	var want []string
	for i := 0; i < 7; i++ {
		who := coretest.Alice
		if i%2 == 1 {
			who = coretest.Carol
		}
		want = append(want, d.AddDays(i).String()+"="+who)
	}
	if strings.Join(rot, ",") != strings.Join(want, ",") {
		t.Fatalf("rotation projection:\n got %v\nwant %v", rot, want)
	}
	// Sorted by day.
	for i := 1; i < len(ag.Items); i++ {
		if ag.Items[i].Day < ag.Items[i-1].Day {
			t.Fatalf("not sorted: %+v", ag.Items)
		}
	}
	// Range limits.
	for _, q := range []string{
		"?from=" + d.String() + "&to=" + d.AddDays(31).String(),
		"?from=" + d.AddDays(2).String() + "&to=" + d.String(),
		"?from=ayer",
	} {
		if status, out := a.do(http.MethodGet, routeURL(coretest.HouseA, "/agenda"+q), coretest.Alice, nil); status != 400 {
			t.Fatalf("agenda %s: %d %s", q, status, out)
		}
	}
	if status, out := a.do(http.MethodGet, routeURL(coretest.HouseA, "/agenda?from="+d.String()+"&to="+d.AddDays(30).String()), coretest.Alice, nil); status != 200 {
		t.Fatalf("31 days: %d %s", status, out)
	}
}

// DueToday is the query for E8: the pending vez of each active task due today
// or overdue, with whose turn it is.
func TestDueToday(t *testing.T) {
	w := choresWorld(t, true)
	a := newAPI(t, w)
	seedOverdue(t, a, taskFixA, 2)
	items, err := chores.DueToday(a.app, coretest.HouseA, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]chores.AgendaItem{}
	for _, it := range items {
		got[it.Task] = it
	}
	if len(items) != 2 || got[taskRotA].Assignee != coretest.Alice || got[taskFixA].Assignee != coretest.Carol || !got[taskFixA].Overdue {
		t.Fatalf("due today: %+v", items)
	}
}

// The agenda range starts at most a year away from today; far ranges are
// rejected and a far start within it projects the right day and turn.
func TestAgendaBounds(t *testing.T) {
	w := choresWorld(t, true)
	a := newAPI(t, w)
	d := today(t)
	for _, from := range []chores.Day{d.AddDays(367), d.AddDays(-367), chores.NewDay(9999, 12, 1), chores.NewDay(1, 1, 1)} {
		q := "?from=" + from.String() + "&to=" + from.AddDays(30).String()
		if status, out := a.do(http.MethodGet, routeURL(coretest.HouseA, "/agenda"+q), coretest.Alice, nil); status != 400 || !strings.Contains(out, "El periodo no es válido") {
			t.Fatalf("agenda %s: %d %s", q, status, out)
		}
	}
	from := d.AddDays(366)
	status, out := a.do(http.MethodGet, routeURL(coretest.HouseA, "/agenda?from="+from.String()+"&to="+from.AddDays(1).String()), coretest.Alice, nil)
	if status != 200 {
		t.Fatalf("agenda +366: %d %s", status, out)
	}
	var ag agendaJSON
	a.mustJSON(out, &ag)
	var rot []string
	for _, it := range ag.Items {
		if it.Task == taskRotA {
			rot = append(rot, it.Day+"="+it.Assignee)
		}
	}
	// Daily turns Alice (today), Carol, …: even offsets are Alice's.
	want := from.String() + "=" + coretest.Alice + "," + from.AddDays(1).String() + "=" + coretest.Carol
	if strings.Join(rot, ",") != want {
		t.Fatalf("far projection: %v, want %s", rot, want)
	}
	if status, _ := a.do(http.MethodGet, routeURL(coretest.HouseA, "/agenda?from="+d.AddDays(-366).String()), coretest.Alice, nil); status != 200 {
		t.Fatalf("agenda -366: %d", status)
	}
}
