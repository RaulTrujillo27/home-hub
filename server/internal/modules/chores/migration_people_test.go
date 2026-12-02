package chores_test

import (
	"slices"
	"testing"

	"github.com/pocketbase/pocketbase/core"

	"github.com/raultrujillo27/home-hub/server/internal/core/coretest"
	"github.com/raultrujillo27/home-hub/server/internal/modules/chores"
)

// C: tasks and history saved before the migration (one fixed person,
// due_to only) move to the new model without losing anything; down is
// coherent and up can run again.
func TestMigrationPeopleUndated(t *testing.T) {
	w := coretest.NewWorld(t, nil)
	app := w.App(t)
	t.Cleanup(app.Cleanup)
	if err := chores.PeopleUndatedDown(app); err != nil {
		t.Fatalf("down: %v", err)
	}
	due := "2026-12-03 11:00:00.000Z"
	task := func(id string, fields map[string]any) {
		data := map[string]any{
			"household": coretest.HouseA, "title": id, "repeat": "every_days", "interval_days": 1, "due_on": due,
		}
		for k, v := range fields {
			data[k] = v
		}
		coretest.Save(t, app, "chores_tasks", id, data)
	}
	task("taskfixed000000", map[string]any{"assign_mode": "fixed", "assignee": coretest.Carol})
	task("taskrotation000", map[string]any{"assign_mode": "rotation", "rotation": []string{coretest.Alice, coretest.Carol}, "turn": coretest.Carol})
	task("taskanyone00000", map[string]any{"assign_mode": "anyone", "paused": true})
	completion := func(id, dueTo string) {
		coretest.Save(t, app, "chores_completions", id, map[string]any{
			"household": coretest.HouseA, "task": "taskfixed000000", "task_title": "Regar", "kind": "done",
			"done_by": coretest.Alice, "due_to": dueTo, "due_on": due, "done_at": "2026-12-03 18:00:00.000Z",
			"prev_due_on": due,
		})
	}
	completion("complfixed00000", coretest.Carol)
	completion("complanyone0000", "")

	if err := chores.PeopleUndatedUp(app); err != nil {
		t.Fatalf("up: %v", err)
	}
	get := func(col, id string) *core.Record {
		t.Helper()
		r, err := app.FindRecordById(col, id)
		if err != nil {
			t.Fatalf("%s %s: %v", col, id, err)
		}
		return r
	}
	r := get("chores_tasks", "taskfixed000000")
	if r.GetString("assign_mode") != "fixed" || !slices.Equal(r.GetStringSlice("assignees"), []string{coretest.Carol}) ||
		r.GetString("assignee") != coretest.Carol || r.GetDateTime("due_on").String() != due || r.GetBool("done") {
		t.Fatalf("fixed: %v", r.PublicExport())
	}
	r = get("chores_tasks", "taskrotation000")
	if r.GetString("assign_mode") != "rotation" || len(r.GetStringSlice("assignees")) != 0 || r.GetString("turn") != coretest.Carol ||
		!slices.Equal(r.GetStringSlice("rotation"), []string{coretest.Alice, coretest.Carol}) || r.GetDateTime("due_on").String() != due {
		t.Fatalf("rotation: %v", r.PublicExport())
	}
	r = get("chores_tasks", "taskanyone00000")
	if r.GetString("assign_mode") != "anyone" || len(r.GetStringSlice("assignees")) != 0 || !r.GetBool("paused") {
		t.Fatalf("anyone: %v", r.PublicExport())
	}
	c := get("chores_completions", "complfixed00000")
	if c.GetString("due_to") != coretest.Carol || !slices.Equal(c.GetStringSlice("due_to_people"), []string{coretest.Carol}) || c.GetDateTime("due_on").String() != due {
		t.Fatalf("completion: %v", c.PublicExport())
	}
	if c := get("chores_completions", "complanyone0000"); len(c.GetStringSlice("due_to_people")) != 0 {
		t.Fatalf("completion for anyone: %v", c.PublicExport())
	}

	// The new shape is accepted: an undated task and its undated mark.
	coretest.Save(t, app, "chores_tasks", "taskonce0000000", map[string]any{
		"household": coretest.HouseA, "title": "Pintar", "repeat": "once", "assign_mode": "fixed",
		"assignees": []string{coretest.Alice, coretest.Carol}, "done": true,
	})
	coretest.Save(t, app, "chores_completions", "complonce000000", map[string]any{
		"household": coretest.HouseA, "task": "taskonce0000000", "task_title": "Pintar", "kind": "done",
		"done_by": coretest.Alice, "due_to_people": []string{coretest.Alice, coretest.Carol}, "done_at": "2026-12-03 18:00:00.000Z",
	})
	// The undated mark of a task that became repeating afterwards (D7).
	coretest.Save(t, app, "chores_completions", "complwasonce000", map[string]any{
		"household": coretest.HouseA, "task": "taskfixed000000", "task_title": "Regar", "kind": "done",
		"done_by": coretest.Alice, "done_at": "2026-12-02 18:00:00.000Z",
	})

	// Down: undated tasks (and their history) go; the rest is as before.
	if err := chores.PeopleUndatedDown(app); err != nil {
		t.Fatalf("second down: %v", err)
	}
	if _, err := app.FindRecordById("chores_tasks", "taskonce0000000"); err == nil {
		t.Fatal("undated task survived down")
	}
	if _, err := app.FindRecordById("chores_completions", "complonce000000"); err == nil {
		t.Fatal("undated history survived down")
	}
	if _, err := app.FindRecordById("chores_completions", "complwasonce000"); err == nil {
		t.Fatal("undated mark of a now repeating task survived down (due_on is required again)")
	}
	if c := get("chores_completions", "complfixed00000"); c.GetDateTime("due_on").String() != due {
		t.Fatalf("dated history after down: %v", c.PublicExport())
	}
	if r := get("chores_tasks", "taskfixed000000"); r.GetString("assignee") != coretest.Carol || r.Collection().Fields.GetByName("assignees") != nil {
		t.Fatalf("after down: %v", r.PublicExport())
	}
	if err := chores.PeopleUndatedUp(app); err != nil {
		t.Fatalf("up again: %v", err)
	}
	if r := get("chores_tasks", "taskfixed000000"); !slices.Equal(r.GetStringSlice("assignees"), []string{coretest.Carol}) {
		t.Fatalf("up again: %v", r.PublicExport())
	}
}
