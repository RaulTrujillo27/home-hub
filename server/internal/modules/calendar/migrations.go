package calendar

import (
	"github.com/pocketbase/pocketbase/core"

	"github.com/raultrujillo27/home-hub/server/internal/core/rules"
)

const (
	colEvents     = "calendar_events"
	colExceptions = "calendar_exceptions"
)

// textPattern: at least one non-blank character and no control characters.
const textPattern = `^[^\p{Cc}]*\S[^\p{Cc}]*$`

// Rules (all on top of rules.ModuleMember, so a disabled module blocks
// everything):
//   - events: any member creates, edits and deletes; no event changes
//     household; created_by/updated_by are set by the hooks whatever the body
//     says;
//   - exceptions ("solo este"): read-only through the records API, written
//     only by the module routes and the event hooks.
var (
	memberRule      = rules.ModuleMember("household", ID)
	eventUpdateRule = memberRule + ` && (@request.body.household:isset = false || @request.body.household = household)`
)

func init() {
	core.AppMigrations.Register(collectionsUp, collectionsDown, "1796774400_calendar_collections.go")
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
	// The editable fields of an occurrence, shared by events and exceptions;
	// required ones are checked by the hooks (a cancelled exception has none).
	content := func() []core.Field {
		return []core.Field{
			&core.TextField{Name: "title", Max: MaxTitle},
			&core.BoolField{Name: "all_day"},
			// UTC instants; all-day: 12:00 local of the first and last day.
			&core.DateField{Name: "start"},
			&core.DateField{Name: "end"},
			&core.RelationField{Name: "members", CollectionId: users.Id, MaxSelect: MaxMembers},
			&core.TextField{Name: "location", Max: MaxLocation},
			&core.TextField{Name: "notes", Max: MaxNotes},
			&core.SelectField{Name: "color", MaxSelect: 1, Values: Colors},
			&core.SelectField{Name: "reminder", MaxSelect: 1, Values: reminderValues},
		}
	}
	created := func() *core.AutodateField { return &core.AutodateField{Name: "created", OnCreate: true} }
	updated := func() *core.AutodateField {
		return &core.AutodateField{Name: "updated", OnCreate: true, OnUpdate: true}
	}

	events := core.NewBaseCollection(colEvents)
	events.ListRule, events.ViewRule = &memberRule, &memberRule
	events.CreateRule, events.UpdateRule, events.DeleteRule = &memberRule, &eventUpdateRule, &memberRule
	events.Fields.Add(household())
	events.Fields.Add(content()...)
	events.Fields.Add(
		&core.SelectField{Name: "repeat", Required: true, MaxSelect: 1, Values: repeatValues},
		// Last day of the series (included), 12:00 local; empty = forever.
		&core.DateField{Name: "repeat_until"},
		user("created_by"),
		user("updated_by"),
		created(), updated(),
	)
	events.AddIndex("idx_calendar_events_household_start", false, "household, start", "")
	if err := app.Save(events); err != nil {
		return err
	}

	exceptions := core.NewBaseCollection(colExceptions)
	exceptions.ListRule, exceptions.ViewRule = &memberRule, &memberRule
	// CreateRule, UpdateRule and DeleteRule stay nil: backend only.
	exceptions.Fields.Add(
		household(),
		// Deleting a series deletes its exceptions.
		&core.RelationField{Name: "event", CollectionId: events.Id, Required: true, MaxSelect: 1, CascadeDelete: true},
		// Original local day of the occurrence ("YYYY-MM-DD").
		&core.TextField{Name: "occurrence_day", Required: true, Pattern: `^\d{4}-\d{2}-\d{2}$`},
		&core.SelectField{Name: "kind", Required: true, MaxSelect: 1, Values: []string{KindCancelled, KindModified}},
	)
	exceptions.Fields.Add(content()...)
	exceptions.Fields.Add(user("updated_by"), created(), updated())
	// One exception per occurrence (the event already fixes the household).
	exceptions.AddIndex("idx_calendar_exceptions_event_day", true, "household, event, occurrence_day", "")
	exceptions.AddIndex("idx_calendar_exceptions_household_day", false, "household, occurrence_day", "")
	exceptions.AddIndex("idx_calendar_exceptions_household_start", false, "household, start", "")
	return app.Save(exceptions)
}

func collectionsDown(app core.App) error {
	for _, name := range []string{colExceptions, colEvents} {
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
