package chores

import (
	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tools/types"

	"github.com/raultrujillo27/home-hub/server/internal/core/rules"
)

const (
	colTasks       = "chores_tasks"
	colCompletions = "chores_completions"
)

// textPattern: at least one non-blank character and no control characters.
const textPattern = `^[^\p{Cc}]*\S[^\p{Cc}]*$`

// Rules (all on top of rules.ModuleMember, so a disabled module blocks
// everything):
//   - tasks: any member creates, edits and deletes (D4); no task changes
//     household; created_by/updated_by are set by the hooks and due_on/turn
//     are moved only by the server, whatever the body says;
//   - completions (history): read-only through the records API, written only
//     by the module routes.
var (
	memberRule     = rules.ModuleMember("household", ID)
	taskUpdateRule = memberRule + ` && (@request.body.household:isset = false || @request.body.household = household)`
)

func init() {
	core.AppMigrations.Register(collectionsUp, collectionsDown, "1796601600_chores_collections.go")
}

func collectionsUp(app core.App) error {
	households, err := app.FindCollectionByNameOrId("households")
	if err != nil {
		return err
	}
	users, err := app.FindCollectionByNameOrId("users")
	if err != nil {
		return err
	}
	household := func() *core.RelationField {
		return &core.RelationField{Name: "household", CollectionId: households.Id, Required: true, MaxSelect: 1, CascadeDelete: true}
	}
	// User references survive the deletion of the user (the reference is unset).
	user := func(name string) *core.RelationField {
		return &core.RelationField{Name: name, CollectionId: users.Id, MaxSelect: 1}
	}
	created := func() *core.AutodateField { return &core.AutodateField{Name: "created", OnCreate: true} }
	updated := func() *core.AutodateField {
		return &core.AutodateField{Name: "updated", OnCreate: true, OnUpdate: true}
	}

	tasks := core.NewBaseCollection(colTasks)
	tasks.ListRule, tasks.ViewRule = &memberRule, &memberRule
	tasks.CreateRule, tasks.UpdateRule, tasks.DeleteRule = &memberRule, &taskUpdateRule, &memberRule
	tasks.Fields.Add(
		household(),
		&core.TextField{Name: "title", Required: true, Max: MaxTitle, Pattern: textPattern},
		&core.TextField{Name: "icon", Max: 16},
		// Repetition (D1); parameters of other types are cleared by the hook.
		&core.SelectField{Name: "repeat", Required: true, MaxSelect: 1, Values: []string{RepeatEveryDays, RepeatWeekdays, RepeatMonthly}},
		&core.NumberField{Name: "interval_days", OnlyInt: true, Min: types.Pointer(0.0), Max: types.Pointer(float64(MaxInterval))},
		&core.SelectField{Name: "weekdays", MaxSelect: 7, Values: weekdayIDs},
		&core.NumberField{Name: "month_day", OnlyInt: true, Min: types.Pointer(0.0), Max: types.Pointer(31.0)},
		// The pending vez: 12:00 of the household-local day, in UTC.
		&core.DateField{Name: "due_on"},
		// Assignment (D5, D7): rotation is ordered; turn is whose it is now.
		&core.SelectField{Name: "assign_mode", Required: true, MaxSelect: 1, Values: []string{AssignFixed, AssignRotation, AssignAnyone}},
		user("assignee"),
		&core.RelationField{Name: "rotation", CollectionId: users.Id, MaxSelect: MaxRotation},
		user("turn"),
		&core.BoolField{Name: "paused"},
		user("created_by"),
		user("updated_by"),
		created(), updated(),
	)
	tasks.AddIndex("idx_chores_tasks_household_due", false, "household, due_on", "")
	if err := app.Save(tasks); err != nil {
		return err
	}

	completions := core.NewBaseCollection(colCompletions)
	completions.ListRule, completions.ViewRule = &memberRule, &memberRule
	// CreateRule, UpdateRule and DeleteRule stay nil: backend only.
	completions.Fields.Add(
		household(),
		// Deleting a task deletes its history (D12).
		&core.RelationField{Name: "task", CollectionId: tasks.Id, Required: true, MaxSelect: 1, CascadeDelete: true},
		// Copy of the title when marked, so the history reads well after a rename.
		&core.TextField{Name: "task_title", Max: MaxTitle},
		&core.SelectField{Name: "kind", Required: true, MaxSelect: 1, Values: []string{KindDone, KindSkipped}},
		user("done_by"),
		user("due_to"),
		&core.DateField{Name: "due_on", Required: true},
		&core.DateField{Name: "done_at", Required: true},
		// State of the task before the mark, to undo it (D13).
		&core.DateField{Name: "prev_due_on"},
		user("prev_turn"),
		created(),
	)
	completions.AddIndex("idx_chores_completions_household_done", false, "household, done_at", "")
	completions.AddIndex("idx_chores_completions_task", false, "household, task, done_at", "")
	return app.Save(completions)
}

func collectionsDown(app core.App) error {
	for _, name := range []string{colCompletions, colTasks} {
		c, err := app.FindCollectionByNameOrId(name)
		if err != nil {
			return err
		}
		if err := app.Delete(c); err != nil {
			return err
		}
	}
	return nil
}
