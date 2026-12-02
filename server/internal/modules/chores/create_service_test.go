package chores_test

import (
	"errors"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tools/router"

	"github.com/raultrujillo27/home-hub/server/internal/core/coretest"
	"github.com/raultrujillo27/home-hub/server/internal/modules/chores"
)

func apiErr(err error) (int, string) {
	var e *router.ApiError
	if errors.As(err, &e) {
		return e.Status, e.Message
	}
	return 0, ""
}

// taskFields are what makes a task: compared between Service and records API.
var taskFields = []string{"household", "title", "icon", "repeat", "interval_days", "weekdays", "month_day", "due_on", "assign_mode",
	"assignee", "assignees", "rotation", "turn", "paused", "done", "created_by", "updated_by"}

// #159: a task created by the Service is identical to one created by hand,
// first vez and turn included, with the actor as author and the same
// activity.
func TestServiceCreateTasksLikeByHand(t *testing.T) {
	w := choresWorld(t, true)
	a := newAPI(t, w)
	svc := chores.NewService()
	in3 := today(t).AddDays(3).String()

	tasks := []chores.NewTask{
		{Title: " Sacar la basura ", Repeat: chores.RepeatWeekdays, Weekdays: []string{"thu", "mon"}, AssignMode: chores.AssignFixed, People: []string{coretest.Carol}},
		{Title: "Fregar", Icon: "🍽️", Repeat: chores.RepeatEveryDays, IntervalDays: 2, AssignMode: chores.AssignRotation, People: []string{coretest.Carol, coretest.Alice}, FirstDay: in3},
		{Title: "Limpiar el horno", Repeat: chores.RepeatOnce, AssignMode: chores.AssignAnyone},
		{Title: "Ordenar el trastero", Repeat: chores.RepeatOnce, AssignMode: chores.AssignFixed, People: []string{coretest.Alice, coretest.Carol}},
		{Title: "Pagar la luz", Repeat: chores.RepeatMonthly, MonthDay: 5, AssignMode: chores.AssignAnyone},
	}
	ids, err := svc.CreateTasks(a.app, chores.CreateTasksInput{HouseholdID: coretest.HouseA, ActorID: coretest.Carol, Tasks: tasks})
	if err != nil || len(ids) != len(tasks) {
		t.Fatalf("CreateTasks = %v, %v", ids, err)
	}
	byHand := []map[string]any{
		{"title": "Sacar la basura", "icon": "", "repeat": "weekdays", "weekdays": []string{"thu", "mon"}, "interval_days": 0, "assign_mode": "fixed", "assignees": []string{coretest.Carol}},
		{"title": "Fregar", "icon": "🍽️", "repeat": "every_days", "interval_days": 2, "assign_mode": "rotation", "rotation": []string{coretest.Carol, coretest.Alice}, "due_on": in3},
		{"title": "Limpiar el horno", "icon": "", "repeat": "once", "interval_days": 0, "assign_mode": "anyone"},
		{"title": "Ordenar el trastero", "icon": "", "repeat": "once", "interval_days": 0, "assign_mode": "fixed", "assignees": []string{coretest.Alice, coretest.Carol}},
		{"title": "Pagar la luz", "icon": "", "repeat": "monthly", "month_day": 5, "interval_days": 0, "assign_mode": "anyone"},
	}
	for i, fields := range byHand {
		ref := a.create(coretest.Carol, fields)
		got, want := a.record("chores_tasks", ids[i]), a.record("chores_tasks", ref.ID)
		for _, f := range taskFields {
			if g, w := got.GetString(f), want.GetString(f); g != w {
				t.Errorf("task %d field %s = %q, by hand %q", i, f, g, w)
			}
		}
	}
	rot, due := a.task(ids[1])
	if rot.GetString("turn") != coretest.Carol || due != today(t).AddDays(3) || rot.GetString("created_by") != coretest.Carol {
		t.Fatalf("rotation task = %v (due %s)", rot, due)
	}
	for _, id := range ids {
		ev, err := a.app.FindFirstRecordByFilter("activity", "household = {:h} && action = 'task_created' && ref_id = {:id}", dbx.Params{"h": coretest.HouseA, "id": id})
		if err != nil || ev.GetString("actor") != coretest.Carol || ev.GetString("module_id") != chores.ID || ev.GetString("summary") != "Ha añadido una tarea" {
			t.Fatalf("activity of %s: %v %v", id, err, ev)
		}
	}
}

func TestServiceCreateTasksValidation(t *testing.T) {
	w := choresWorld(t, true)
	a := newAPI(t, w)
	svc := chores.NewService()
	ok := chores.NewTask{Title: "Regar", Repeat: chores.RepeatEveryDays, IntervalDays: 3, AssignMode: chores.AssignAnyone}
	every := func(t chores.NewTask) chores.NewTask {
		if t.Repeat == "" {
			t.Repeat, t.IntervalDays = chores.RepeatEveryDays, 1
		}
		if t.AssignMode == "" {
			t.AssignMode = chores.AssignAnyone
		}
		return t
	}
	cases := []struct {
		name string
		task chores.NewTask
		msg  string
	}{
		{"empty title", every(chores.NewTask{Title: "  "}), "Tarea 2: El título es obligatorio."},
		{"long title", every(chores.NewTask{Title: strings.Repeat("a", 61)}), "Tarea 2: El título no puede superar 60 caracteres."},
		{"bad repeat", chores.NewTask{Title: "X", Repeat: "yearly", AssignMode: chores.AssignAnyone}, "Tarea 2: La repetición no es válida."},
		{"no repeat", chores.NewTask{Title: "X", AssignMode: chores.AssignAnyone}, "Tarea 2: Elige cómo se repite la tarea."},
		{"interval 0", chores.NewTask{Title: "X", Repeat: chores.RepeatEveryDays, AssignMode: chores.AssignAnyone}, "Tarea 2: La repetición debe ser entre 1 y 365 días."},
		{"no weekdays", chores.NewTask{Title: "X", Repeat: chores.RepeatWeekdays, AssignMode: chores.AssignAnyone}, "Tarea 2: Elige al menos un día de la semana."},
		{"bad weekday", chores.NewTask{Title: "X", Repeat: chores.RepeatWeekdays, Weekdays: []string{"jueves"}, AssignMode: chores.AssignAnyone}, "Tarea 2: Los días de la semana no son válidos."},
		{"month day 32", chores.NewTask{Title: "X", Repeat: chores.RepeatMonthly, MonthDay: 32, AssignMode: chores.AssignAnyone}, "Tarea 2: Elige el día del mes (del 1 al 31)."},
		{"no assign mode", chores.NewTask{Title: "X", Repeat: chores.RepeatOnce}, "Tarea 2: Elige a quién le toca la tarea."},
		{"fixed without people", every(chores.NewTask{Title: "X", AssignMode: chores.AssignFixed}), "Tarea 2: Elige a la persona o personas a las que les toca."},
		{"rotation without people", every(chores.NewTask{Title: "X", AssignMode: chores.AssignRotation}), "Tarea 2: Elige al menos una persona para los turnos."},
		{"anyone with people", every(chores.NewTask{Title: "X", People: []string{coretest.Alice}}), "Tarea 2: Una tarea de cualquiera no lleva personas."},
		{"undated by turns", chores.NewTask{Title: "X", Repeat: chores.RepeatOnce, AssignMode: chores.AssignRotation, People: []string{coretest.Alice}}, "Tarea 2: Las tareas sin fecha no pueden ir por turnos."},
		{"undated with first day", chores.NewTask{Title: "X", Repeat: chores.RepeatOnce, AssignMode: chores.AssignAnyone, FirstDay: today(t).String()}, "Tarea 2: Una tarea sin fecha no tiene primer día."},
		{"bad first day", every(chores.NewTask{Title: "X", FirstDay: "mañana"}), "Tarea 2: La fecha no es válida."},
		{"first day in the past", every(chores.NewTask{Title: "X", FirstDay: today(t).AddDays(-1).String()}), "Tarea 2: La primera vez no puede ser anterior a hoy."},
		{"first day too far", every(chores.NewTask{Title: "X", FirstDay: today(t).AddDays(367).String()}), "Tarea 2: La primera vez no puede ser dentro de más de un año."},
		{"fixed person of another house", every(chores.NewTask{Title: "X", AssignMode: chores.AssignFixed, People: []string{coretest.Alice, coretest.Bob}}), "Tarea 2: Cada persona elegida debe ser miembro de la casa."},
		{"rotation person of another house", every(chores.NewTask{Title: "X", AssignMode: chores.AssignRotation, People: []string{coretest.Bob}}), "Tarea 2: Cada persona de los turnos debe ser miembro de la casa."},
		{"unknown person", every(chores.NewTask{Title: "X", AssignMode: chores.AssignFixed, People: []string{"nobody000000000"}}), "Tarea 2: Cada persona elegida debe ser miembro de la casa."},
	}
	before := a.count("chores_tasks", nil)
	for _, c := range cases {
		in := chores.CreateTasksInput{HouseholdID: coretest.HouseA, ActorID: coretest.Alice, Tasks: []chores.NewTask{ok, c.task}}
		if status, msg := apiErr(svc.ValidateTasks(a.app, in)); status != 400 || msg != c.msg {
			t.Errorf("%s: ValidateTasks = %d %q, want 400 %q", c.name, status, msg, c.msg)
		}
		_, err := svc.CreateTasks(a.app, in)
		if status, msg := apiErr(err); status != 400 || msg != c.msg {
			t.Errorf("%s: CreateTasks = %d %q (%v), want 400 %q", c.name, status, msg, err, c.msg)
		}
	}
	for name, in := range map[string]chores.CreateTasksInput{
		"none":     {HouseholdID: coretest.HouseA, ActorID: coretest.Alice},
		"too many": {HouseholdID: coretest.HouseA, ActorID: coretest.Alice, Tasks: slices.Repeat([]chores.NewTask{ok}, chores.MaxCreateTasks+1)},
	} {
		if status, _ := apiErr(svc.ValidateTasks(a.app, in)); status != 400 {
			t.Errorf("%s: ValidateTasks status %d", name, status)
		}
		_, err := svc.CreateTasks(a.app, in)
		if status, _ := apiErr(err); status != 400 {
			t.Errorf("%s: CreateTasks err %v", name, err)
		}
	}
	if err := svc.ValidateTasks(a.app, chores.CreateTasksInput{HouseholdID: coretest.HouseA, ActorID: coretest.Alice, Tasks: []chores.NewTask{ok, ok}}); err != nil {
		t.Fatalf("ValidateTasks valid: %v", err)
	}
	if a.count("chores_tasks", nil) != before || a.count("activity", dbx.HashExp{"action": "task_created"}) != 0 {
		t.Fatal("rejected or validate-only calls saved something")
	}
}

// Isolation (#159): actor of another household, household without the
// module, module disabled → 403; people of another household → 400; nothing
// saved.
func TestServiceCreateTasksIsolation(t *testing.T) {
	w := choresWorld(t, true)
	a := newAPI(t, w)
	svc := chores.NewService()
	task := chores.NewTask{Title: "Intrusa", Repeat: chores.RepeatOnce, AssignMode: chores.AssignAnyone}
	in := func(house, actor string, ts ...chores.NewTask) chores.CreateTasksInput {
		if len(ts) == 0 {
			ts = []chores.NewTask{task}
		}
		return chores.CreateTasksInput{HouseholdID: house, ActorID: actor, Tasks: ts}
	}
	check := func(name string, c chores.CreateTasksInput, status int) {
		t.Helper()
		if s, msg := apiErr(svc.ValidateTasks(a.app, c)); s != status {
			t.Errorf("%s: ValidateTasks = %d %q, want %d", name, s, msg, status)
		}
		_, err := svc.CreateTasks(a.app, c)
		if s, _ := apiErr(err); s != status {
			t.Errorf("%s: CreateTasks = %v, want %d", name, err, status)
		}
	}
	before := a.count("chores_tasks", nil)
	check("actor of B into A", in(coretest.HouseA, coretest.Bob), 403)
	check("actor of A into B", in(coretest.HouseB, coretest.Alice), 403)
	check("Carol into C (module off there)", in(coretest.HouseC, coretest.Carol), 403)
	check("platform admin without membership", in(coretest.HouseA, coretest.Admin), 403)
	check("unknown actor", in(coretest.HouseA, "nobody000000000"), 403)
	check("missing household", in("nohouse00000000", coretest.Alice), 403)
	check("fixed to a person of B", in(coretest.HouseA, coretest.Alice, chores.NewTask{Title: "X", Repeat: chores.RepeatOnce, AssignMode: chores.AssignFixed, People: []string{coretest.Bob}}), 400)
	// Carol is in A and C: Bob (B) is not valid in A even from her.
	check("turns with a person of B via a member of two houses", in(coretest.HouseA, coretest.Carol, chores.NewTask{Title: "X", Repeat: chores.RepeatEveryDays, IntervalDays: 1,
		AssignMode: chores.AssignRotation, People: []string{coretest.Carol, coretest.Bob}}), 400)
	if status, _ := a.do(http.MethodPut, "/api/hub/households/"+coretest.HouseA+"/modules/chores", coretest.Alice, map[string]any{"enabled": false}); status != 200 {
		t.Fatal("disable")
	}
	check("module disabled in A", in(coretest.HouseA, coretest.Alice), 403)
	if a.count("chores_tasks", nil) != before || a.count("activity", dbx.HashExp{"action": "task_created"}) != 0 {
		t.Fatal("a rejected call saved something")
	}
}

// All or nothing, inside the caller's transaction too.
func TestServiceCreateTasksAllOrNothing(t *testing.T) {
	w := choresWorld(t, true)
	a := newAPI(t, w)
	svc := chores.NewService()
	before := a.count("chores_tasks", nil)
	ok := chores.NewTask{Title: "Bien", Repeat: chores.RepeatOnce, AssignMode: chores.AssignAnyone}
	_, err := svc.CreateTasks(a.app, chores.CreateTasksInput{HouseholdID: coretest.HouseA, ActorID: coretest.Alice,
		Tasks: []chores.NewTask{ok, {Title: "Mal", Repeat: chores.RepeatOnce, AssignMode: chores.AssignFixed, People: []string{coretest.Bob}}}})
	if s, _ := apiErr(err); s != 400 || a.count("chores_tasks", nil) != before {
		t.Fatalf("partial save: %v", err)
	}
	boom := errors.New("caller failed")
	err = a.app.RunInTransaction(func(tx core.App) error {
		if _, err := svc.CreateTasks(tx, chores.CreateTasksInput{HouseholdID: coretest.HouseA, ActorID: coretest.Alice, Tasks: []chores.NewTask{ok}}); err != nil {
			return err
		}
		return boom
	})
	if !errors.Is(err, boom) || a.count("chores_tasks", nil) != before {
		t.Fatalf("transaction: %v, tasks %d", err, a.count("chores_tasks", nil))
	}
}

// MaxTasks holds for the Service too.
func TestServiceCreateTasksCap(t *testing.T) {
	w := choresWorld(t, true)
	a := newAPI(t, w)
	existing := a.count("chores_tasks", dbx.HashExp{"household": coretest.HouseA})
	col, err := a.app.FindCollectionByNameOrId("chores_tasks")
	if err != nil {
		t.Fatal(err)
	}
	const left = 2
	for i := existing; i < chores.MaxTasks-left; i++ {
		r := core.NewRecord(col)
		r.Load(map[string]any{"household": coretest.HouseA, "title": "T", "repeat": "every_days", "interval_days": 1, "assign_mode": "anyone", "due_on": stored(t, today(t))})
		if err := a.app.SaveNoValidate(r); err != nil {
			t.Fatal(err)
		}
	}
	svc := chores.NewService()
	many := slices.Repeat([]chores.NewTask{{Title: "X", Repeat: chores.RepeatOnce, AssignMode: chores.AssignAnyone}}, left+1)
	over := chores.CreateTasksInput{HouseholdID: coretest.HouseA, ActorID: coretest.Alice, Tasks: many}
	want := "Esta casa ya tiene el máximo de 200 tareas."
	if s, msg := apiErr(svc.ValidateTasks(a.app, over)); s != 400 || !strings.Contains(msg, want) {
		t.Fatalf("ValidateTasks over cap: %d %q", s, msg)
	}
	_, err = svc.CreateTasks(a.app, over)
	if s, msg := apiErr(err); s != 400 || !strings.Contains(msg, want) {
		t.Fatalf("CreateTasks over cap: %v", err)
	}
	if n := a.count("chores_tasks", dbx.HashExp{"household": coretest.HouseA}); n != chores.MaxTasks-left {
		t.Fatalf("tasks = %d", n)
	}
	over.Tasks = many[:left]
	if _, err := svc.CreateTasks(a.app, over); err != nil {
		t.Fatalf("up to the cap: %v", err)
	}
}
