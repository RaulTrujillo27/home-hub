// Package chores is the household chores module (docs/modules/chores.md):
// tasks that repeat (every N days, on some weekdays or monthly) or are done
// once (with or without a date), assigned to specific people, by turns or
// to anyone, with a history of who did what.
// Tasks are written through PocketBase's records API, guarded by the rules in
// migrations.go and the hooks in hooks.go (other modules create them through
// the public Service, create.go); the history is written only by the
// module routes (done, skip, postpone, undo) and the agenda projects the next
// veces. Due days are household-local days (recurrence.go).
package chores

import (
	"github.com/pocketbase/pocketbase/core"
)

// ID is the module id.
const ID = "chores"

// Limits.
const (
	MaxTitle    = 60
	MaxInterval = 365
	MaxRotation = 20
	// MaxPeople is the most specific people a task may have.
	MaxPeople = 20
	// MaxTasks is the most tasks a household may have.
	MaxTasks = 200
	// MaxDoneUndated is how many done once tasks (dated or not; outside MaxTasks, #150
	// D5) a household keeps: marking one more purges the oldest done ones,
	// with their history.
	MaxDoneUndated = 1000
	// MaxAgendaOffset bounds how far from today an agenda may start (days).
	MaxAgendaOffset = 366
	// MaxAgendaDays is the longest agenda range, both ends included.
	MaxAgendaDays = 31
	// MaxFirstDays is how far ahead the first vez of a new task may be.
	MaxFirstDays = 366
)

// Module plugs chores into cmd/hub/main.go. Importing the package registers
// its migration.
type Module struct{}

// ID implements modules.Module.
func (Module) ID() string { return ID }

// Dependencies implements modules.Module: chores needs no other module.
func (Module) Dependencies() []string { return nil }

// Register implements modules.Module.
func (Module) Register(app core.App) error {
	app.OnRecordValidate(colTasks).BindFunc(validateTask)
	app.OnRecordCreateRequest(colTasks).BindFunc(createTaskRequest)
	app.OnRecordUpdateRequest(colTasks).BindFunc(updateTaskRequest)
	// D7: whoever leaves a household leaves its rotations and its tasks.
	app.OnRecordDelete("memberships").BindFunc(memberLeft)
	app.OnServe().BindFunc(bindRoutes)
	return registerPush(app)
}
