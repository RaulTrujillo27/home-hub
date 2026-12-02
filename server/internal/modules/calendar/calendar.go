// Package calendar is the household calendar module (#131): events with or
// without a time, single or repeating (daily, weekly, monthly, yearly), with
// the people involved, place, notes, colour and a reminder, sent as push
// notices (push.go, E8).
//
// A repeating event is one series (calendar_events) plus exceptions
// (calendar_exceptions) for the occurrences edited or deleted one by one
// ("solo este"); the server expands series in the household's timezone
// (recurrence.go) and the web never computes repetitions. Events are written
// through PocketBase's records API, guarded by the rules in migrations.go and
// the hooks in hooks.go, or created by other modules through the public
// Service (create.go); exceptions only by the module routes.
package calendar

import (
	"github.com/pocketbase/pocketbase/core"
)

// ID is the module id.
const ID = "calendar"

// Limits (spec §3, §5, D9).
const (
	MaxTitle    = 100
	MaxLocation = 200
	MaxNotes    = 2000
	MaxMembers  = 20
	// MaxEvents is the most events a household may have (a series is one).
	MaxEvents = 2000
	// MaxDurationDays is the longest an event may last.
	MaxDurationDays = 31
	// MinYear and MaxYear bound every date.
	MinYear = 1900
	MaxYear = 2100
	// MaxRangeDays is the longest occurrences range, both ends included.
	MaxRangeDays = 62
	// MaxRangeYears bounds how far from today a range may start.
	MaxRangeYears = 5
	// MaxOccurrences is the most occurrences in one answer (then truncated).
	MaxOccurrences = 1500
	// MaxExceptions is the most occurrences of one series that can be edited
	// or deleted one by one.
	MaxExceptions = 500
)

// Colors is the fixed palette (D3); the first one is the default.
var Colors = []string{"blue", "green", "orange", "red", "purple", "teal", "pink", "gray"}

// Reminders (D4: all-day events only allow none or the day before).
const (
	ReminderNone      = "none"
	Reminder10Minutes = "10m"
	ReminderHour      = "1h"
	ReminderDay       = "1d"
)

var reminderValues = []string{ReminderNone, Reminder10Minutes, ReminderHour, ReminderDay}

// Exception kinds.
const (
	KindCancelled = "cancelled"
	KindModified  = "modified"
)

// Module plugs calendar into cmd/hub/main.go. Importing the package registers
// its migration.
type Module struct{}

// ID implements modules.Module.
func (Module) ID() string { return ID }

// Dependencies implements modules.Module: calendar needs no other module.
func (Module) Dependencies() []string { return nil }

// Register implements modules.Module.
func (Module) Register(app core.App) error {
	app.OnRecordValidate(colEvents).BindFunc(validateEvent)
	app.OnRecordValidate(colExceptions).BindFunc(validateException)
	app.OnRecordCreateRequest(colEvents).BindFunc(createEventRequest)
	app.OnRecordUpdateRequest(colEvents).BindFunc(updateEventRequest)
	app.OnServe().BindFunc(bindRoutes)
	return registerPush(app)
}
