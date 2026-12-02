package chores

import (
	"slices"

	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"
)

func init() {
	core.AppMigrations.Register(peopleUndatedUp, peopleUndatedDown, "1796947200_chores_people_undated.go")
}

// peopleUndatedUp (#151): tasks "once, undated" (repeat "once", done) and
// several specific people per task (assignees), also in the history
// (due_to_people; due_on becomes optional: an undated mark has no vez).
// Existing fixed tasks keep their person in assignees and existing history
// its due_to in due_to_people. assignee and due_to stay, filled with the
// first person, so the web deployed before Phase 2 keeps working.
func peopleUndatedUp(app core.App) error {
	users, err := app.FindCollectionByNameOrId("users")
	if err != nil {
		return err
	}
	tasks, err := app.FindCollectionByNameOrId(colTasks)
	if err != nil {
		return err
	}
	repeat := tasks.Fields.GetByName("repeat").(*core.SelectField)
	if !slices.Contains(repeat.Values, RepeatOnce) {
		repeat.Values = append(repeat.Values, RepeatOnce)
	}
	tasks.Fields.Add(
		&core.RelationField{Name: "assignees", CollectionId: users.Id, MaxSelect: MaxPeople},
		// An undated task already done (no longer active, D5).
		&core.BoolField{Name: "done"},
	)
	if err := app.Save(tasks); err != nil {
		return err
	}
	completions, err := app.FindCollectionByNameOrId(colCompletions)
	if err != nil {
		return err
	}
	completions.Fields.GetByName("due_on").(*core.DateField).Required = false
	completions.Fields.Add(&core.RelationField{Name: "due_to_people", CollectionId: users.Id, MaxSelect: MaxPeople})
	if err := app.Save(completions); err != nil {
		return err
	}
	// Plain SQL: no hooks, no timestamps touched.
	if _, err := app.DB().NewQuery(
		"UPDATE {{" + colTasks + "}} SET [[assignees]] = json_array([[assignee]]) WHERE [[assign_mode]] = 'fixed' AND [[assignee]] != ''",
	).Execute(); err != nil {
		return err
	}
	_, err = app.DB().NewQuery(
		"UPDATE {{" + colCompletions + "}} SET [[due_to_people]] = json_array([[due_to]]) WHERE [[due_to]] != ''",
	).Execute()
	return err
}

// peopleUndatedDown deletes the undated tasks (and, by cascade, their
// history) and any other mark without vez, keeps the first person of each task in assignee and of each mark
// in due_to, and removes the new fields.
func peopleUndatedDown(app core.App) error {
	once, err := app.FindAllRecords(colTasks, dbx.HashExp{"repeat": RepeatOnce})
	if err != nil {
		return err
	}
	for _, r := range once {
		if err := app.Delete(r); err != nil {
			return err
		}
	}
	// Undated marks of tasks that became repeating afterwards (D7) have no
	// vez, which is required again below.
	if _, err := app.DB().NewQuery(
		"DELETE FROM {{" + colCompletions + "}} WHERE [[due_on]] = '' OR [[due_on]] IS NULL",
	).Execute(); err != nil {
		return err
	}
	if _, err := app.DB().NewQuery(
		"UPDATE {{" + colTasks + "}} SET [[assignee]] = COALESCE(json_extract([[assignees]], '$[0]'), '') WHERE [[assign_mode]] = 'fixed' AND json_array_length([[assignees]]) > 0",
	).Execute(); err != nil {
		return err
	}
	if _, err := app.DB().NewQuery(
		"UPDATE {{" + colCompletions + "}} SET [[due_to]] = json_extract([[due_to_people]], '$[0]') WHERE json_array_length([[due_to_people]]) > 0",
	).Execute(); err != nil {
		return err
	}
	tasks, err := app.FindCollectionByNameOrId(colTasks)
	if err != nil {
		return err
	}
	repeat := tasks.Fields.GetByName("repeat").(*core.SelectField)
	repeat.Values = slices.DeleteFunc(repeat.Values, func(v string) bool { return v == RepeatOnce })
	tasks.Fields.RemoveByName("assignees")
	tasks.Fields.RemoveByName("done")
	if err := app.Save(tasks); err != nil {
		return err
	}
	completions, err := app.FindCollectionByNameOrId(colCompletions)
	if err != nil {
		return err
	}
	completions.Fields.GetByName("due_on").(*core.DateField).Required = true
	completions.Fields.RemoveByName("due_to_people")
	return app.Save(completions)
}
