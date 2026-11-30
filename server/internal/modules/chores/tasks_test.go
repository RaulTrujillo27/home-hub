package chores_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"

	"github.com/raultrujillo27/home-hub/server/internal/core/coretest"
	"github.com/raultrujillo27/home-hub/server/internal/modules/chores"
)

func TestTaskValidation(t *testing.T) {
	w := choresWorld(t, true)
	a := newAPI(t, w)
	cases := []struct {
		name   string
		fields map[string]any
		status int
		msg    string
	}{
		{"empty title", map[string]any{"title": "  "}, 400, "El título es obligatorio"},
		{"long title", map[string]any{"title": strings.Repeat("a", 61)}, 400, "El título no puede superar 60 caracteres"},
		{"control chars", map[string]any{"title": "a\u0007b"}, 400, "caracteres de control"},
		{"title 60", map[string]any{"title": strings.Repeat("á", 60)}, 200, `"title":"` + strings.Repeat("á", 60) + `"`},
		{"no repeat", map[string]any{"repeat": ""}, 400, "Elige cómo se repite la tarea"},
		{"bad repeat", map[string]any{"repeat": "yearly"}, 400, ""},
		{"interval 0", map[string]any{"interval_days": 0}, 400, "entre 1 y 365 días"},
		{"interval 366", map[string]any{"interval_days": 366}, 400, ""},
		{"interval 365", map[string]any{"interval_days": 365}, 200, `"interval_days":365`},
		{"weekdays empty", map[string]any{"repeat": "weekdays", "weekdays": []string{}}, 400, "Elige al menos un día de la semana"},
		{"weekdays ok", map[string]any{"repeat": "weekdays", "weekdays": []string{"mon", "thu"}}, 200, `"weekdays":["mon","thu"]`},
		{"month day 0", map[string]any{"repeat": "monthly", "month_day": 0}, 400, "Elige el día del mes"},
		{"month day 32", map[string]any{"repeat": "monthly", "month_day": 32}, 400, ""},
		{"month day 31", map[string]any{"repeat": "monthly", "month_day": 31}, 200, `"month_day":31`},
		{"no assign mode", map[string]any{"assign_mode": ""}, 400, "Elige a quién le toca"},
		{"fixed without person", map[string]any{"assign_mode": "fixed"}, 400, "Elige a la persona"},
		{"rotation without people", map[string]any{"assign_mode": "rotation"}, 400, "Elige al menos una persona para los turnos"},
		{"icon too long", map[string]any{"icon": strings.Repeat("x", 17)}, 400, "El icono no es válido"},
	}
	for _, c := range cases {
		status, out := a.do(http.MethodPost, tasksURL, coretest.Alice, newTask(c.fields))
		if status != c.status || !strings.Contains(out, c.msg) {
			t.Errorf("%s: %d %s, want %d %q", c.name, status, out, c.status, c.msg)
		}
	}
	// Same checks on update.
	status, out := a.do(http.MethodPatch, tasksURL+"/"+taskRotA, coretest.Carol, map[string]any{"title": ""})
	if status != 400 || !strings.Contains(out, "El título es obligatorio") {
		t.Fatalf("update empty title: %d %s", status, out)
	}
	status, out = a.do(http.MethodPatch, tasksURL+"/"+taskRotA, coretest.Carol, map[string]any{"repeat": "weekdays"})
	if status != 400 || !strings.Contains(out, "Elige al menos un día de la semana") {
		t.Fatalf("update to weekdays without days: %d %s", status, out)
	}
}

// Parameters that do not belong to the repetition type are cleared.
func TestTaskRepeatNormalized(t *testing.T) {
	w := choresWorld(t, true)
	a := newAPI(t, w)
	status, out := a.do(http.MethodPost, tasksURL, coretest.Alice, newTask(map[string]any{
		"repeat": "monthly", "month_day": 31, "interval_days": 3, "weekdays": []string{"mon"},
		"assign_mode": "anyone", "assignee": coretest.Carol, "rotation": []string{coretest.Alice},
	}))
	if status != 200 {
		t.Fatalf("create: %d %s", status, out)
	}
	var r struct {
		ID           string   `json:"id"`
		IntervalDays int      `json:"interval_days"`
		Weekdays     []string `json:"weekdays"`
		Assignee     string   `json:"assignee"`
		Rotation     []string `json:"rotation"`
		Turn         string   `json:"turn"`
	}
	a.mustJSON(out, &r)
	if r.IntervalDays != 0 || len(r.Weekdays) != 0 || r.Assignee != "" || len(r.Rotation) != 0 || r.Turn != "" {
		t.Fatalf("not normalized: %+v", r)
	}
}

func TestTaskPeopleMustBeMembers(t *testing.T) {
	w := choresWorld(t, true)
	a := newAPI(t, w)
	before := a.count("chores_tasks", nil)
	cases := []map[string]any{
		{"assign_mode": "fixed", "assignee": coretest.Bob},
		{"assign_mode": "fixed", "assignee": coretest.Admin},
		{"assign_mode": "rotation", "rotation": []string{coretest.Alice, coretest.Bob}},
	}
	for _, c := range cases {
		status, out := a.do(http.MethodPost, tasksURL, coretest.Alice, newTask(c))
		if status != 400 || !strings.Contains(out, "miembro de la casa") {
			t.Errorf("create %v: %d %s", c, status, out)
		}
	}
	if a.count("chores_tasks", nil) != before {
		t.Fatal("a task was created")
	}
	for _, c := range []map[string]any{
		{"assignee": coretest.Bob},
		{"rotation": []string{coretest.Alice, coretest.Carol, coretest.Bob}},
	} {
		id := taskFixA
		if _, ok := c["rotation"]; ok {
			id = taskRotA
		}
		status, out := a.do(http.MethodPatch, tasksURL+"/"+id, coretest.Alice, c)
		if status != 400 || !strings.Contains(out, "miembro de la casa") {
			t.Errorf("update %v: %d %s", c, status, out)
		}
	}
	if r, _ := a.task(taskFixA); r.GetString("assignee") != coretest.Carol {
		t.Fatal("assignee changed")
	}
	if r, _ := a.task(taskRotA); len(r.GetStringSlice("rotation")) != 2 {
		t.Fatal("rotation changed")
	}
	// Members are fine, in the chosen order; the first one starts.
	status, out := a.do(http.MethodPost, tasksURL, coretest.Alice, newTask(map[string]any{
		"assign_mode": "rotation", "rotation": []string{coretest.Carol, coretest.Alice},
	}))
	if status != 200 || !strings.Contains(out, `"rotation":["`+coretest.Carol+`","`+coretest.Alice+`"]`) || !strings.Contains(out, `"turn":"`+coretest.Carol+`"`) {
		t.Fatalf("rotation of members: %d %s", status, out)
	}
}

// Any member edits and deletes; created_by cannot be forged nor changed,
// updated_by is who edited; deleting a task deletes its history (D12).
func TestTaskAuthorship(t *testing.T) {
	w := choresWorld(t, true)
	a := newAPI(t, w)
	status, out := a.do(http.MethodPost, tasksURL, coretest.Carol, newTask(map[string]any{"created_by": coretest.Alice, "updated_by": coretest.Alice}))
	if status != 200 {
		t.Fatalf("create: %d %s", status, out)
	}
	var created struct {
		ID string `json:"id"`
	}
	a.mustJSON(out, &created)
	r, _ := a.task(created.ID)
	if r.GetString("created_by") != coretest.Carol || r.GetString("updated_by") != coretest.Carol {
		t.Fatalf("forged authorship: %s %s", r.GetString("created_by"), r.GetString("updated_by"))
	}

	status, out = a.do(http.MethodPatch, tasksURL+"/"+taskRotA, coretest.Carol, map[string]any{"title": "Basura y reciclaje", "created_by": coretest.Carol, "updated_by": coretest.Alice})
	if status != 200 {
		t.Fatalf("Carol edits Alice's task: %d %s", status, out)
	}
	r, _ = a.task(taskRotA)
	if r.GetString("created_by") != coretest.Alice || r.GetString("updated_by") != coretest.Carol || r.GetString("title") != "Basura y reciclaje" {
		t.Fatalf("after edit: created_by=%s updated_by=%s title=%s", r.GetString("created_by"), r.GetString("updated_by"), r.GetString("title"))
	}

	if status, out := a.mark(coretest.HouseA, taskRotA, "done", coretest.Alice, today(t), nil); status != 200 {
		t.Fatalf("done: %d %s", status, out)
	}
	if status, _ := a.do(http.MethodDelete, tasksURL+"/"+taskRotA, coretest.Carol, nil); status != 204 {
		t.Fatalf("Carol deletes Alice's task: %d", status)
	}
	if a.record("chores_tasks", taskRotA) != nil || a.count("chores_completions", dbx.HashExp{"task": taskRotA}) != 0 {
		t.Fatal("task or its history survived")
	}
}

// due_on and turn are moved only by the server; on create the first day
// cannot be in the past and calendar repetitions start on a matching day.
func TestTaskDueAndTurnServerOnly(t *testing.T) {
	w := choresWorld(t, true)
	a := newAPI(t, w)
	d := today(t)

	status, out := a.do(http.MethodPatch, tasksURL+"/"+taskRotA, coretest.Alice, map[string]any{
		"due_on": stored(t, d.AddDays(5)), "turn": coretest.Carol,
	})
	if status != 200 {
		t.Fatalf("patch due/turn: %d %s", status, out)
	}
	r, due := a.task(taskRotA)
	if due != d || r.GetString("turn") != coretest.Alice {
		t.Fatalf("client moved due_on/turn: %s %s", due, r.GetString("turn"))
	}

	// Create: default today; past rejected; future accepted (date-only or datetime).
	status, out = a.do(http.MethodPost, tasksURL, coretest.Alice, newTask(nil))
	var c struct {
		ID string `json:"id"`
	}
	a.mustJSON(out, &c)
	if _, due := a.task(c.ID); status != 200 || due != d {
		t.Fatalf("default first day: %d %s", status, out)
	}
	status, out = a.do(http.MethodPost, tasksURL, coretest.Alice, newTask(map[string]any{"due_on": d.AddDays(-1).String()}))
	if status != 400 || !strings.Contains(out, "La primera vez no puede ser anterior a hoy") {
		t.Fatalf("first day in the past: %d %s", status, out)
	}
	status, out = a.do(http.MethodPost, tasksURL, coretest.Alice, newTask(map[string]any{"due_on": d.AddDays(400).String()}))
	if status != 400 {
		t.Fatalf("first day too far: %d %s", status, out)
	}
	status, out = a.do(http.MethodPost, tasksURL, coretest.Alice, newTask(map[string]any{"due_on": d.AddDays(3).String()}))
	a.mustJSON(out, &c)
	if _, due := a.task(c.ID); status != 200 || due != d.AddDays(3) {
		t.Fatalf("date-only first day: %d %s", status, out)
	}
	status, out = a.do(http.MethodPost, tasksURL, coretest.Alice, newTask(map[string]any{"due_on": stored(t, d.AddDays(2))}))
	a.mustJSON(out, &c)
	if r, due := a.task(c.ID); status != 200 || due != d.AddDays(2) || r.GetDateTime("due_on").String() != stored(t, d.AddDays(2)) {
		t.Fatalf("datetime first day: %d %s", status, out)
	}
	// Weekdays: the first day moves to the first matching day.
	target := d.AddDays(3)
	status, out = a.do(http.MethodPost, tasksURL, coretest.Alice, newTask(map[string]any{
		"repeat": "weekdays", "weekdays": []string{weekdayID(target)}, "due_on": d.String(),
	}))
	a.mustJSON(out, &c)
	if _, due := a.task(c.ID); status != 200 || due != target {
		t.Fatalf("weekday first day: %d %s, due %s want %s", status, out, due, target)
	}

	// Changing the repetition recalculates from today; other edits do not.
	if status, out := a.mark(coretest.HouseA, taskRotA, "postpone", coretest.Alice, d, nil); status != 200 {
		t.Fatalf("postpone: %d %s", status, out)
	}
	a.do(http.MethodPatch, tasksURL+"/"+taskRotA, coretest.Alice, map[string]any{"title": "Basura"})
	if _, due := a.task(taskRotA); due != d.AddDays(1) {
		t.Fatalf("title edit moved due to %s", due)
	}
	status, out = a.do(http.MethodPatch, tasksURL+"/"+taskRotA, coretest.Alice, map[string]any{
		"repeat": "weekdays", "weekdays": []string{weekdayID(d.AddDays(4))},
	})
	if _, due := a.task(taskRotA); status != 200 || due != d.AddDays(4) {
		t.Fatalf("repeat change: %d %s, due %s", status, out, due)
	}
	// Changing the rotation without the current turn starts with the first one.
	status, out = a.do(http.MethodPatch, tasksURL+"/"+taskRotA, coretest.Alice, map[string]any{"rotation": []string{coretest.Carol}})
	if r, _ := a.task(taskRotA); status != 200 || r.GetString("turn") != coretest.Carol {
		t.Fatalf("rotation change: %d %s", status, out)
	}
}

// D10: one event when a task is created, without its title; marking does not
// add events.
func TestTaskActivity(t *testing.T) {
	w := choresWorld(t, true)
	a := newAPI(t, w)
	status, out := a.do(http.MethodPost, tasksURL, coretest.Carol, newTask(map[string]any{"title": "Título privado"}))
	if status != 200 {
		t.Fatalf("create: %d %s", status, out)
	}
	events, err := a.app.FindAllRecords("activity", dbx.HashExp{"household": coretest.HouseA, "module_id": "chores"})
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != 1 {
		t.Fatalf("events = %d, want 1", len(events))
	}
	e := events[0]
	if e.GetString("action") != "task_created" || e.GetString("actor") != coretest.Carol || e.GetString("ref_collection") != "chores_tasks" ||
		strings.Contains(e.GetString("summary"), "privado") || e.GetString("summary") != "Ha añadido una tarea" {
		t.Fatalf("event: %v", e.PublicExport())
	}
	for _, action := range []string{"done", "postpone"} {
		_, due := a.task(taskFixA)
		if status, out := a.mark(coretest.HouseA, taskFixA, action, coretest.Alice, due, nil); status != 200 {
			t.Fatalf("%s: %d %s", action, status, out)
		}
	}
	if n := a.count("activity", dbx.HashExp{"household": coretest.HouseA, "module_id": "chores"}); n != 1 {
		t.Fatalf("events after marking = %d", n)
	}
}

// D7: whoever leaves the household leaves every rotation (and does not come
// back on rejoining); a fixed task of theirs goes to "anyone"; a rotation left
// without people goes to "anyone".
func TestMemberLeavesHousehold(t *testing.T) {
	w := choresWorld(t, true)
	a := newAPI(t, w)
	// Carol has the turn now.
	a.do(http.MethodPost, routeURL(coretest.HouseA, "/tasks/"+taskRotA+"/done"), coretest.Alice, map[string]any{"due_on": today(t).String()})
	// A rotation with Carol only.
	status, out := a.do(http.MethodPost, tasksURL, coretest.Alice, newTask(map[string]any{"assign_mode": "rotation", "rotation": []string{coretest.Carol}}))
	if status != 200 {
		t.Fatalf("create: %d %s", status, out)
	}
	var onlyCarol struct {
		ID string `json:"id"`
	}
	a.mustJSON(out, &onlyCarol)
	if r, _ := a.task(taskRotA); r.GetString("turn") != coretest.Carol {
		t.Fatalf("turn before leaving: %s", r.GetString("turn"))
	}

	if status, out := a.do(http.MethodDelete, "/api/hub/households/"+coretest.HouseA+"/members/"+coretest.Carol, coretest.Carol, nil); status != 204 && status != 200 {
		t.Fatalf("Carol leaves: %d %s", status, out)
	}

	r, _ := a.task(taskRotA)
	if got := r.GetStringSlice("rotation"); len(got) != 1 || got[0] != coretest.Alice || r.GetString("turn") != coretest.Alice || r.GetString("assign_mode") != "rotation" {
		t.Fatalf("rotation after leaving: %v turn %s", got, r.GetString("turn"))
	}
	r, _ = a.task(taskFixA)
	if r.GetString("assign_mode") != "anyone" || r.GetString("assignee") != "" {
		t.Fatalf("fixed task after leaving: %s %s", r.GetString("assign_mode"), r.GetString("assignee"))
	}
	r, _ = a.task(onlyCarol.ID)
	if r.GetString("assign_mode") != "anyone" || len(r.GetStringSlice("rotation")) != 0 || r.GetString("turn") != "" {
		t.Fatalf("rotation of one after leaving: %s %v", r.GetString("assign_mode"), r.GetStringSlice("rotation"))
	}
	// Tasks of other households are untouched.
	if r, _ := a.task(taskB); r.GetString("assignee") != coretest.Bob {
		t.Fatal("B's task changed")
	}
}

// Deleting an account or a whole household with tasks works: the references
// are cleaned up and the agenda still answers.
func TestAccountAndHouseholdDeletion(t *testing.T) {
	w := choresWorld(t, true)
	a := newAPI(t, w)
	if status, out := a.mark(coretest.HouseA, taskRotA, "done", coretest.Carol, today(t), nil); status != 200 {
		t.Fatalf("done: %d %s", status, out)
	}
	carol := a.record("users", coretest.Carol)
	if err := a.app.Delete(carol); err != nil {
		t.Fatalf("delete account: %v", err)
	}
	if status, out := a.do(http.MethodGet, routeURL(coretest.HouseA, "/agenda"), coretest.Alice, nil); status != 200 || strings.Contains(out, coretest.Carol) {
		t.Fatalf("agenda after account deletion: %d %s", status, out)
	}
	if a.count("chores_completions", dbx.HashExp{"task": taskRotA}) != 1 {
		t.Fatal("history lost with the account")
	}
	house := a.record("households", coretest.HouseA)
	if err := a.app.Delete(house); err != nil {
		t.Fatalf("delete household: %v", err)
	}
	if a.count("chores_tasks", dbx.HashExp{"household": coretest.HouseA}) != 0 || a.count("chores_completions", dbx.HashExp{"household": coretest.HouseA}) != 0 {
		t.Fatal("household data survived")
	}
	if r, _ := a.task(taskB); r.GetString("assignee") != coretest.Bob {
		t.Fatal("B's task changed")
	}
}

// A household has at most chores.MaxTasks tasks.
func TestTaskCap(t *testing.T) {
	w := choresWorld(t, true)
	a := newAPI(t, w)
	existing := a.count("chores_tasks", dbx.HashExp{"household": coretest.HouseA})
	col, err := a.app.FindCollectionByNameOrId("chores_tasks")
	if err != nil {
		t.Fatal(err)
	}
	for i := existing; i < chores.MaxTasks; i++ {
		r := core.NewRecord(col)
		r.Load(map[string]any{"household": coretest.HouseA, "title": "T", "repeat": "every_days", "interval_days": 1, "assign_mode": "anyone", "due_on": stored(t, today(t))})
		if err := a.app.SaveNoValidate(r); err != nil {
			t.Fatal(err)
		}
	}
	status, out := a.do(http.MethodPost, tasksURL, coretest.Alice, newTask(nil))
	if status != 400 || !strings.Contains(out, "Esta casa ya tiene el máximo de 200 tareas") {
		t.Fatalf("over cap: %d %s", status, out)
	}
	if n := a.count("chores_tasks", dbx.HashExp{"household": coretest.HouseA}); n != chores.MaxTasks {
		t.Fatalf("tasks = %d", n)
	}
	// Other households are not affected.
	status, out = a.do(http.MethodPost, tasksURL, coretest.Bob, newTask(map[string]any{"household": coretest.HouseB}))
	if status != 200 {
		t.Fatalf("B create: %d %s", status, out)
	}
}
