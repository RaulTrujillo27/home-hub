package chores_test

import (
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"

	"github.com/raultrujillo27/home-hub/server/internal/core/coretest"
	"github.com/raultrujillo27/home-hub/server/internal/modules/chores"
)

// taskJSON is the part of a task record the new tests read.
type taskJSON struct {
	ID         string   `json:"id"`
	Repeat     string   `json:"repeat"`
	DueOn      string   `json:"due_on"`
	Done       bool     `json:"done"`
	AssignMode string   `json:"assign_mode"`
	Assignee   string   `json:"assignee"`
	Assignees  []string `json:"assignees"`
	Rotation   []string `json:"rotation"`
	Interval   int      `json:"interval_days"`
	Weekdays   []string `json:"weekdays"`
	MonthDay   int      `json:"month_day"`
}

// create posts a task to house A as user and decodes it (fails unless 200).
func (a *api) create(user string, fields map[string]any) taskJSON {
	a.t.Helper()
	status, out := a.do(http.MethodPost, tasksURL, user, newTask(fields))
	if status != 200 {
		a.t.Fatalf("create %v: %d %s", fields, status, out)
	}
	var r taskJSON
	a.mustJSON(out, &r)
	return r
}

func (a *api) markUndated(task, action, user string) (int, string) {
	return a.do(http.MethodPost, routeURL(coretest.HouseA, "/tasks/"+task+"/"+action), user, map[string]any{})
}

func (a *api) agenda(user string) agendaFull {
	a.t.Helper()
	status, out := a.do(http.MethodGet, routeURL(coretest.HouseA, "/agenda"), user, nil)
	if status != 200 {
		a.t.Fatalf("agenda: %d %s", status, out)
	}
	var ag agendaFull
	a.mustJSON(out, &ag)
	return ag
}

type agendaFull struct {
	Items []struct {
		Task      string   `json:"task"`
		Day       string   `json:"day"`
		Assignee  string   `json:"assignee"`
		Assignees []string `json:"assignees"`
		Pending   bool     `json:"pending"`
	} `json:"items"`
	Undated []struct {
		Task       string   `json:"task"`
		Title      string   `json:"title"`
		Icon       string   `json:"icon"`
		AssignMode string   `json:"assign_mode"`
		Assignee   string   `json:"assignee"`
		Assignees  []string `json:"assignees"`
	} `json:"undated"`
}

func (ag agendaFull) undatedIDs() []string {
	var ids []string
	for _, u := range ag.Undated {
		ids = append(ids, u.Task)
	}
	return ids
}

func (ag agendaFull) hasDated(task string) bool {
	for _, it := range ag.Items {
		if it.Task == task {
			return true
		}
	}
	return false
}

// A: "una vez, sin fecha": no date (whatever the client sends), no repeat
// parameters, not by turns (D1).
func TestUndatedCreate(t *testing.T) {
	w := choresWorld(t, true)
	a := newAPI(t, w)
	r := a.create(coretest.Alice, map[string]any{
		"repeat": "once", "interval_days": 3, "weekdays": []string{"mon"}, "month_day": 5,
		"due_on": today(t).AddDays(3).String(), "done": true,
		"assign_mode": "fixed", "assignees": []string{coretest.Carol, coretest.Alice},
	})
	if r.Repeat != "once" || r.DueOn != "" || r.Done || r.Interval != 0 || len(r.Weekdays) != 0 || r.MonthDay != 0 {
		t.Fatalf("undated task: %+v", r)
	}
	if !slices.Equal(r.Assignees, []string{coretest.Carol, coretest.Alice}) || r.Assignee != coretest.Carol || r.AssignMode != "fixed" {
		t.Fatalf("people: %+v", r)
	}
	// D1: no turns for an undated task (create and edit).
	status, out := a.do(http.MethodPost, tasksURL, coretest.Alice, newTask(map[string]any{
		"repeat": "once", "assign_mode": "rotation", "rotation": []string{coretest.Alice, coretest.Carol},
	}))
	if status != 400 || !strings.Contains(out, "Las tareas sin fecha no pueden ir por turnos") {
		t.Fatalf("once by turns: %d %s", status, out)
	}
	status, out = a.do(http.MethodPatch, tasksURL+"/"+taskRotA, coretest.Alice, map[string]any{"repeat": "once"})
	if status != 400 || !strings.Contains(out, "por turnos") {
		t.Fatalf("rotation to once: %d %s", status, out)
	}
	// "done" from the client is ignored on edit too.
	status, out = a.do(http.MethodPatch, tasksURL+"/"+r.ID, coretest.Alice, map[string]any{"done": true, "due_on": today(t).String()})
	if got, _ := a.task(r.ID); status != 200 || got.GetBool("done") || !got.GetDateTime("due_on").IsZero() {
		t.Fatalf("client set done/due_on: %d %s", status, out)
	}
	// Anyone works too.
	if r := a.create(coretest.Carol, map[string]any{"repeat": "once", "assign_mode": "anyone"}); r.AssignMode != "anyone" || len(r.Assignees) != 0 {
		t.Fatalf("anyone: %+v", r)
	}
}

// B: one or more specific people, members, no duplicates, at most 20.
func TestTaskPeopleValidation(t *testing.T) {
	w := choresWorld(t, true)
	a := newAPI(t, w)
	before := a.count("chores_tasks", nil)
	many := []string{}
	for i := 0; i < chores.MaxPeople+1; i++ {
		many = append(many, fmt.Sprintf("usermany%07d", i))
	}
	cases := []struct {
		name   string
		fields map[string]any
		msg    string
	}{
		{"no people", map[string]any{"assign_mode": "fixed", "assignees": []string{}}, "Elige a la persona"},
		{"other house", map[string]any{"assign_mode": "fixed", "assignees": []string{coretest.Alice, coretest.Bob}}, "miembro de la casa"},
		{"admin", map[string]any{"assign_mode": "fixed", "assignees": []string{coretest.Admin}}, "miembro de la casa"},
		{"other house, undated", map[string]any{"repeat": "once", "assign_mode": "fixed", "assignees": []string{coretest.Bob}}, "miembro de la casa"},
		{"too many", map[string]any{"assign_mode": "fixed", "assignees": many}, "Elige como mucho 20 personas"},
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
	// Duplicates collapse to one, in order.
	r := a.create(coretest.Alice, map[string]any{"assign_mode": "fixed", "assignees": []string{coretest.Carol, coretest.Alice, coretest.Carol}})
	if !slices.Equal(r.Assignees, []string{coretest.Carol, coretest.Alice}) {
		t.Fatalf("duplicates: %v", r.Assignees)
	}
	// Edit: adding someone of another house is rejected and changes nothing.
	status, out := a.do(http.MethodPatch, tasksURL+"/"+r.ID, coretest.Alice, map[string]any{"assignees": []string{coretest.Carol, coretest.Bob}})
	if status != 400 || !strings.Contains(out, "miembro de la casa") {
		t.Fatalf("edit with Bob: %d %s", status, out)
	}
	if got, _ := a.task(r.ID); !slices.Equal(got.GetStringSlice("assignees"), []string{coretest.Carol, coretest.Alice}) {
		t.Fatalf("people changed: %v", got.GetStringSlice("assignees"))
	}
	// Other modes clear the people.
	status, out = a.do(http.MethodPatch, tasksURL+"/"+r.ID, coretest.Alice, map[string]any{"assign_mode": "anyone"})
	if got, _ := a.task(r.ID); status != 200 || len(got.GetStringSlice("assignees")) != 0 || got.GetString("assignee") != "" {
		t.Fatalf("anyone keeps people: %d %s", status, out)
	}
}

// C: the deployed web (before Phase 2) still sends and reads "assignee".
func TestLegacyAssigneeCompat(t *testing.T) {
	w := choresWorld(t, true)
	a := newAPI(t, w)
	r := a.create(coretest.Alice, map[string]any{"assign_mode": "fixed", "assignee": coretest.Carol})
	if !slices.Equal(r.Assignees, []string{coretest.Carol}) || r.Assignee != coretest.Carol {
		t.Fatalf("legacy create: %+v", r)
	}
	status, out := a.do(http.MethodPatch, tasksURL+"/"+r.ID, coretest.Alice, map[string]any{"assign_mode": "fixed", "assignee": coretest.Alice})
	if got, _ := a.task(r.ID); status != 200 || !slices.Equal(got.GetStringSlice("assignees"), []string{coretest.Alice}) || got.GetString("assignee") != coretest.Alice {
		t.Fatalf("legacy edit: %d %s", status, out)
	}
	// A task with two people edited by the old web (same assignee): kept.
	two := a.create(coretest.Alice, map[string]any{"assign_mode": "fixed", "assignees": []string{coretest.Alice, coretest.Carol}})
	status, out = a.do(http.MethodPatch, tasksURL+"/"+two.ID, coretest.Carol, map[string]any{
		"title": "Otra", "assign_mode": "fixed", "assignee": coretest.Alice, "rotation": []string{},
	})
	if got, _ := a.task(two.ID); status != 200 || !slices.Equal(got.GetStringSlice("assignees"), []string{coretest.Alice, coretest.Carol}) {
		t.Fatalf("old web edit of two people: %d %s", status, out)
	}
	// A row in the old shape (assignee only) stays fixed when edited.
	status, out = a.do(http.MethodPatch, tasksURL+"/"+taskFixA, coretest.Alice, map[string]any{"title": "Regar las plantas"})
	if got, _ := a.task(taskFixA); status != 200 || got.GetString("assign_mode") != "fixed" || !slices.Equal(got.GetStringSlice("assignees"), []string{coretest.Carol}) {
		t.Fatalf("old-shape row: %d %s", status, out)
	}
	// The agenda keeps "assignee" (first person) and adds "assignees".
	ag := a.agenda(coretest.Alice)
	for _, it := range ag.Items {
		if it.Task == two.ID && (it.Assignee != coretest.Alice || !slices.Equal(it.Assignees, []string{coretest.Alice, coretest.Carol})) {
			t.Fatalf("agenda item: %+v", it)
		}
		if it.Task == taskRotA && it.Pending && !slices.Equal(it.Assignees, []string{coretest.Alice}) {
			t.Fatalf("rotation item: %+v", it)
		}
	}
}

// A: done → no longer active, one history entry with everyone it was for;
// a second mark is 409; skip and postpone are refused (D4); undo brings it
// back (D5).
func TestUndatedMarkAndUndo(t *testing.T) {
	w := choresWorld(t, true)
	a := newAPI(t, w)
	r := a.create(coretest.Alice, map[string]any{"title": "Pintar los radiadores", "repeat": "once", "assign_mode": "fixed", "assignees": []string{coretest.Alice, coretest.Carol}})

	ag := a.agenda(coretest.Carol)
	if !slices.Contains(ag.undatedIDs(), r.ID) || ag.hasDated(r.ID) {
		t.Fatalf("pending undated not in its block: %+v", ag)
	}
	for _, u := range ag.Undated {
		if u.Task == r.ID && (u.Title != "Pintar los radiadores" || u.AssignMode != "fixed" || u.Assignee != coretest.Alice || !slices.Equal(u.Assignees, []string{coretest.Alice, coretest.Carol})) {
			t.Fatalf("undated item: %+v", u)
		}
	}
	for _, action := range []string{"skip", "postpone"} {
		status, out := a.markUndated(r.ID, action, coretest.Carol)
		if status != 400 || !strings.Contains(out, "Las tareas sin fecha no se pueden saltar ni posponer") {
			t.Fatalf("%s undated: %d %s", action, status, out)
		}
	}
	// A due day sent for an undated task means the client is stale.
	if status, out := a.mark(coretest.HouseA, r.ID, "done", coretest.Carol, today(t), nil); status != 409 {
		t.Fatalf("done with a day: %d %s", status, out)
	}

	status, out := a.markUndated(r.ID, "done", coretest.Carol)
	if status != 200 {
		t.Fatalf("done: %d %s", status, out)
	}
	var res struct {
		Task       taskJSON `json:"task"`
		Completion struct {
			ID          string   `json:"id"`
			Kind        string   `json:"kind"`
			DoneBy      string   `json:"done_by"`
			DueTo       string   `json:"due_to"`
			DueToPeople []string `json:"due_to_people"`
			DueOn       string   `json:"due_on"`
			DoneAt      string   `json:"done_at"`
		} `json:"completion"`
	}
	a.mustJSON(out, &res)
	c := res.Completion
	if c.Kind != "done" || c.DoneBy != coretest.Carol || c.DueTo != coretest.Alice || !slices.Equal(c.DueToPeople, []string{coretest.Alice, coretest.Carol}) || c.DueOn != "" || c.DoneAt == "" {
		t.Fatalf("completion: %+v", c)
	}
	if !res.Task.Done || res.Task.DueOn != "" {
		t.Fatalf("task after done: %+v", res.Task)
	}
	if status, out := a.markUndated(r.ID, "done", coretest.Alice); status != 409 || !strings.Contains(out, "Esta tarea ya estaba hecha") {
		t.Fatalf("second done: %d %s", status, out)
	}
	if n := a.count("chores_completions", dbx.HashExp{"task": r.ID}); n != 1 {
		t.Fatalf("completions = %d", n)
	}
	if ag := a.agenda(coretest.Alice); slices.Contains(ag.undatedIDs(), r.ID) || ag.hasDated(r.ID) {
		t.Fatal("done undated task still listed")
	}

	status, out = a.do(http.MethodPost, routeURL(coretest.HouseA, "/tasks/"+r.ID+"/undo"), coretest.Alice, map[string]any{"completion": c.ID})
	if status != 200 {
		t.Fatalf("undo: %d %s", status, out)
	}
	if got, _ := a.task(r.ID); got.GetBool("done") || !got.GetDateTime("due_on").IsZero() {
		t.Fatalf("after undo: done=%v due=%v", got.GetBool("done"), got.GetDateTime("due_on"))
	}
	if a.count("chores_completions", dbx.HashExp{"task": r.ID}) != 0 || !slices.Contains(a.agenda(coretest.Alice).undatedIDs(), r.ID) {
		t.Fatal("undo did not bring it back")
	}

	// Two people at once: one entry, 409 to the rest.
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
			statuses[i], _ = a.markUndated(r.ID, "done", user)
		}(i)
	}
	wg.Wait()
	ok := 0
	for _, s := range statuses {
		switch s {
		case 200:
			ok++
		case 409:
		default:
			t.Fatalf("concurrent statuses %v", statuses)
		}
	}
	if ok != 1 || a.count("chores_completions", dbx.HashExp{"task": r.ID}) != 1 {
		t.Fatalf("concurrent: %v", statuses)
	}

	// Paused: not listed and cannot be marked.
	p := a.create(coretest.Alice, map[string]any{"repeat": "once", "assign_mode": "anyone", "paused": true})
	if status, out := a.markUndated(p.ID, "done", coretest.Alice); status != 400 || !strings.Contains(out, "en pausa") {
		t.Fatalf("paused: %d %s", status, out)
	}
	if slices.Contains(a.agenda(coretest.Alice).undatedIDs(), p.ID) {
		t.Fatal("paused undated listed")
	}
}

// D7: switching kinds on edit.
func TestUndatedEditKind(t *testing.T) {
	w := choresWorld(t, true)
	a := newAPI(t, w)
	d := today(t)
	// Repeating → undated: the date goes away.
	status, out := a.do(http.MethodPatch, tasksURL+"/"+taskFixA, coretest.Alice, map[string]any{"repeat": "once"})
	if got, _ := a.task(taskFixA); status != 200 || !got.GetDateTime("due_on").IsZero() || got.GetString("repeat") != "once" {
		t.Fatalf("to once: %d %s", status, out)
	}
	// Undated → every 3 days: starts today.
	status, out = a.do(http.MethodPatch, tasksURL+"/"+taskFixA, coretest.Alice, map[string]any{"repeat": "every_days", "interval_days": 3})
	if _, due := a.task(taskFixA); status != 200 || due != d {
		t.Fatalf("to every 3 days: %d %s, due %s", status, out, due)
	}
	// A done undated task → weekdays: pending again, first matching day.
	r := a.create(coretest.Alice, map[string]any{"repeat": "once", "assign_mode": "anyone"})
	if status, out := a.markUndated(r.ID, "done", coretest.Alice); status != 200 {
		t.Fatalf("done: %d %s", status, out)
	}
	target := d.AddDays(2)
	status, out = a.do(http.MethodPatch, tasksURL+"/"+r.ID, coretest.Alice, map[string]any{"repeat": "weekdays", "weekdays": []string{weekdayID(target)}})
	got, due := a.task(r.ID)
	if status != 200 || got.GetBool("done") || due != target {
		t.Fatalf("done once to weekdays: %d %s, due %s", status, out, due)
	}
}

// D5: done undated tasks do not count for the cap.
func TestUndatedDoneOutsideCap(t *testing.T) {
	w := choresWorld(t, true)
	a := newAPI(t, w)
	existing := a.count("chores_tasks", dbx.HashExp{"household": coretest.HouseA})
	col, err := a.app.FindCollectionByNameOrId("chores_tasks")
	if err != nil {
		t.Fatal(err)
	}
	for i := existing; i < chores.MaxTasks; i++ {
		r := core.NewRecord(col)
		r.Load(map[string]any{"household": coretest.HouseA, "title": "T", "repeat": "once", "assign_mode": "anyone", "done": i == existing})
		if err := a.app.SaveNoValidate(r); err != nil {
			t.Fatal(err)
		}
	}
	if status, out := a.do(http.MethodPost, tasksURL, coretest.Alice, newTask(nil)); status != 200 {
		t.Fatalf("199 active: %d %s", status, out)
	}
	if status, out := a.do(http.MethodPost, tasksURL, coretest.Alice, newTask(nil)); status != 400 || !strings.Contains(out, "máximo de 200") {
		t.Fatalf("200 active: %d %s", status, out)
	}
}

// B: a repeating task for several people: everyone sees it as theirs, one
// mark is done for all and the people stay.
func TestRepeatingSeveralPeople(t *testing.T) {
	w := choresWorld(t, true)
	a := newAPI(t, w)
	d := today(t)
	r := a.create(coretest.Alice, map[string]any{"interval_days": 1, "assign_mode": "fixed", "assignees": []string{coretest.Carol, coretest.Alice}})
	items, err := chores.DueToday(a.app, coretest.HouseA, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, it := range items {
		if it.Task == r.ID {
			found = true
			if it.Assignee != coretest.Carol || !slices.Equal(it.Assignees, []string{coretest.Carol, coretest.Alice}) {
				t.Fatalf("due today item: %+v", it)
			}
		}
	}
	if !found {
		t.Fatal("not due today")
	}
	status, out := a.mark(coretest.HouseA, r.ID, "done", coretest.Alice, d, nil)
	if status != 200 || !strings.Contains(out, `"due_to_people":["`+coretest.Carol+`","`+coretest.Alice+`"]`) {
		t.Fatalf("done: %d %s", status, out)
	}
	got, due := a.task(r.ID)
	if due != d.AddDays(1) || !slices.Equal(got.GetStringSlice("assignees"), []string{coretest.Carol, coretest.Alice}) {
		t.Fatalf("after done: %s %v", due, got.GetStringSlice("assignees"))
	}
	if status, _ := a.mark(coretest.HouseA, r.ID, "done", coretest.Carol, d, nil); status != 409 {
		t.Fatalf("second done: %d", status)
	}
	// Undated tasks are never in DueToday (D3).
	u := a.create(coretest.Alice, map[string]any{"repeat": "once", "assign_mode": "anyone"})
	items, err = chores.DueToday(a.app, coretest.HouseA, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	for _, it := range items {
		if it.Task == u.ID {
			t.Fatal("undated task in DueToday")
		}
	}
}

// D: whoever leaves is removed from every task; a task left without people
// goes to anyone; tasks of other houses are untouched.
func TestMemberLeavesSeveralPeople(t *testing.T) {
	w := choresWorld(t, true)
	a := newAPI(t, w)
	both := a.create(coretest.Alice, map[string]any{"repeat": "once", "assign_mode": "fixed", "assignees": []string{coretest.Carol, coretest.Alice}})
	onlyCarol := a.create(coretest.Alice, map[string]any{"assign_mode": "fixed", "assignees": []string{coretest.Carol}})
	if status, out := a.do(http.MethodDelete, "/api/hub/households/"+coretest.HouseA+"/members/"+coretest.Carol, coretest.Carol, nil); status != 204 && status != 200 {
		t.Fatalf("Carol leaves: %d %s", status, out)
	}
	got, _ := a.task(both.ID)
	if got.GetString("assign_mode") != "fixed" || !slices.Equal(got.GetStringSlice("assignees"), []string{coretest.Alice}) || got.GetString("assignee") != coretest.Alice {
		t.Fatalf("two people after leaving: %s %v %s", got.GetString("assign_mode"), got.GetStringSlice("assignees"), got.GetString("assignee"))
	}
	got, _ = a.task(onlyCarol.ID)
	if got.GetString("assign_mode") != "anyone" || len(got.GetStringSlice("assignees")) != 0 || got.GetString("assignee") != "" {
		t.Fatalf("one person after leaving: %s %v", got.GetString("assign_mode"), got.GetStringSlice("assignees"))
	}
	if r, _ := a.task(taskB); r.GetString("assignee") != coretest.Bob {
		t.Fatal("B's task changed")
	}
}

// Isolation of the new fields and routes: B cannot see, mark or undo A's
// undated tasks, and the undated block only lists the route's house.
func TestUndatedIsolation(t *testing.T) {
	w := choresWorld(t, true)
	a := newAPI(t, w)
	r := a.create(coretest.Alice, map[string]any{"title": "Ordenar el trastero", "repeat": "once", "assign_mode": "fixed", "assignees": []string{coretest.Alice}})
	b := map[string]any{"household": coretest.HouseB, "title": "Secreto sin fecha", "repeat": "once", "assign_mode": "anyone"}
	status, out := a.do(http.MethodPost, tasksURL, coretest.Bob, newTask(b))
	if status != 200 {
		t.Fatalf("B create: %d %s", status, out)
	}
	for _, action := range []string{"done", "undo"} {
		if status, _ := a.do(http.MethodPost, routeURL(coretest.HouseA, "/tasks/"+r.ID+"/"+action), coretest.Bob, map[string]any{}); status != 403 {
			t.Fatalf("Bob %s on A: %d", action, status)
		}
		// Through his own house: 404.
		if status, _ := a.do(http.MethodPost, routeURL(coretest.HouseB, "/tasks/"+r.ID+"/"+action), coretest.Bob, map[string]any{"completion": "x"}); status != 404 {
			t.Fatalf("Bob %s via B: %d", action, status)
		}
	}
	if got, _ := a.task(r.ID); got.GetBool("done") {
		t.Fatal("Bob marked A's task")
	}
	// Assigning A's task to Bob (and Bob's to Alice) is refused.
	if status, out := a.do(http.MethodPatch, tasksURL+"/"+r.ID, coretest.Alice, map[string]any{"assignees": []string{coretest.Bob}}); status != 400 {
		t.Fatalf("assign Bob: %d %s", status, out)
	}
	status, out = a.do(http.MethodGet, routeURL(coretest.HouseA, "/agenda"), coretest.Carol, nil)
	if status != 200 || !strings.Contains(out, r.ID) || strings.Contains(out, "Secreto sin fecha") {
		t.Fatalf("agenda A: %d %s", status, out)
	}
	status, out = a.do(http.MethodGet, routeURL(coretest.HouseB, "/agenda"), coretest.Bob, nil)
	if status != 200 || strings.Contains(out, r.ID) || strings.Contains(out, "Ordenar el trastero") || !strings.Contains(out, "Secreto sin fecha") {
		t.Fatalf("agenda B: %d %s", status, out)
	}
}

// Isolation matrix for an undated task with specific people.
func TestChoresUndatedTasksIsolation(t *testing.T) {
	coretest.AssertIsolation(t, coretest.Case{
		Collection: "chores_tasks",
		Fields: map[string]any{
			"title": "Pintar", "repeat": "once", "assign_mode": "fixed", "assignees": []string{coretest.Carol},
		},
		Setup: func(app core.App) error {
			enableAll(t, app)
			return nil
		},
		Register: register,
	})
}

// Undo restores what the mark changed only while the task keeps its kind:
// if it went from undated to repeating (or back) in between, 409.
func TestUndoAfterKindChange(t *testing.T) {
	w := choresWorld(t, true)
	a := newAPI(t, w)
	undo := func(task, completion string) (int, string) {
		return a.do(http.MethodPost, routeURL(coretest.HouseA, "/tasks/"+task+"/undo"), coretest.Alice, map[string]any{"completion": completion})
	}
	var res struct {
		Completion struct {
			ID string `json:"id"`
		} `json:"completion"`
	}
	// Undated mark, then the task becomes repeating.
	r := a.create(coretest.Alice, map[string]any{"repeat": "once", "assign_mode": "anyone"})
	_, out := a.markUndated(r.ID, "done", coretest.Alice)
	a.mustJSON(out, &res)
	if status, out := a.do(http.MethodPatch, tasksURL+"/"+r.ID, coretest.Alice, map[string]any{"repeat": "every_days", "interval_days": 2}); status != 200 {
		t.Fatalf("to repeating: %d %s", status, out)
	}
	before, due := a.task(r.ID)
	status, out := undo(r.ID, res.Completion.ID)
	if status != 409 || !strings.Contains(out, "La tarea ha cambiado desde que se marcó") {
		t.Fatalf("undo undated mark of a repeating task: %d %s", status, out)
	}
	if after, d := a.task(r.ID); d != due || after.GetBool("done") != before.GetBool("done") || a.count("chores_completions", dbx.HashExp{"task": r.ID}) != 1 {
		t.Fatal("undo changed something")
	}
	// Dated mark, then the task becomes undated.
	_, out = a.mark(coretest.HouseA, taskFixA, "done", coretest.Alice, today(t), nil)
	a.mustJSON(out, &res)
	if status, out := a.do(http.MethodPatch, tasksURL+"/"+taskFixA, coretest.Alice, map[string]any{"repeat": "once"}); status != 200 {
		t.Fatalf("to undated: %d %s", status, out)
	}
	status, out = undo(taskFixA, res.Completion.ID)
	if status != 409 || !strings.Contains(out, "La tarea ha cambiado desde que se marcó") {
		t.Fatalf("undo dated mark of an undated task: %d %s", status, out)
	}
	if got, _ := a.task(taskFixA); !got.GetDateTime("due_on").IsZero() || a.count("chores_completions", dbx.HashExp{"task": taskFixA}) != 1 {
		t.Fatal("undo changed something")
	}
}

// Done undated tasks are kept up to chores.MaxDoneUndated per household:
// marking one more purges the oldest done ones (by when they were marked),
// with their history; other households are untouched.
func TestDoneUndatedPurge(t *testing.T) {
	w := choresWorld(t, true)
	a := newAPI(t, w)
	col, err := a.app.FindCollectionByNameOrId("chores_tasks")
	if err != nil {
		t.Fatal(err)
	}
	seed := func(house, id string) {
		r := core.NewRecord(col)
		if id != "" {
			r.Id = id
		}
		r.Load(map[string]any{"household": house, "title": "Hecha", "repeat": "once", "assign_mode": "anyone", "done": true})
		if err := a.app.SaveNoValidate(r); err != nil {
			t.Fatal(err)
		}
	}
	err = a.app.RunInTransaction(func(tx core.App) error {
		for i := 0; i < chores.MaxDoneUndated; i++ {
			r := core.NewRecord(col)
			if i == 0 {
				r.Id = "taskoldestdone0"
			}
			r.Load(map[string]any{"household": coretest.HouseA, "title": "Hecha", "repeat": "once", "assign_mode": "anyone", "done": true})
			if err := tx.SaveNoValidate(r); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	seed(coretest.HouseB, "taskdoneb000000")
	coretest.Save(t, a.app, "chores_completions", "compoldestdone0", map[string]any{
		"household": coretest.HouseA, "task": "taskoldestdone0", "task_title": "Hecha", "kind": "done",
		"done_by": coretest.Alice, "done_at": "2026-01-01 10:00:00.000Z",
	})
	// The oldest one was marked long ago.
	if _, err := a.app.DB().NewQuery("UPDATE chores_tasks SET updated = '2026-01-01 10:00:00.000Z' WHERE id = 'taskoldestdone0'").Execute(); err != nil {
		t.Fatal(err)
	}
	done := func(house string) int {
		return a.count("chores_tasks", dbx.HashExp{"household": house, "repeat": "once", "done": true})
	}

	r := a.create(coretest.Alice, map[string]any{"repeat": "once", "assign_mode": "anyone"})
	if status, out := a.markUndated(r.ID, "done", coretest.Alice); status != 200 {
		t.Fatalf("done: %d %s", status, out)
	}
	if n := done(coretest.HouseA); n != chores.MaxDoneUndated {
		t.Fatalf("done undated in A = %d, want %d", n, chores.MaxDoneUndated)
	}
	if a.record("chores_tasks", "taskoldestdone0") != nil || a.record("chores_completions", "compoldestdone0") != nil {
		t.Fatal("the oldest done task (or its history) survived")
	}
	if got, _ := a.task(r.ID); !got.GetBool("done") {
		t.Fatal("the task just marked was purged")
	}
	if done(coretest.HouseB) != 1 {
		t.Fatal("B was purged")
	}
}
