// Package board is the Tablón module: short notes shared by a household
// (docs/modules/board.md). Notes are read and written through PocketBase's
// records API, guarded by the rules in migrations.go; this package only adds
// the activity event on create.
package board

import (
	"github.com/pocketbase/pocketbase/core"

	"github.com/raultrujillo27/home-hub/server/internal/core/activity"
)

// ID is the module id.
const ID = "board"

// Module plugs the board into cmd/hub/main.go. Importing the package
// registers its migration.
type Module struct{}

// ID implements modules.Module.
func (Module) ID() string { return ID }

// Dependencies implements modules.Module: the board needs no other module.
func (Module) Dependencies() []string { return nil }

// Register implements modules.Module.
func (Module) Register(app core.App) error {
	app.OnRecordCreateRequest(collection).BindFunc(recordNoteCreated)
	return nil
}

// recordNoteCreated saves the note and its "note_created" event in the same
// transaction: if the event fails, the note is not created. The summary has no
// note text, so the feed keeps nothing of a note once it is deleted.
func recordNoteCreated(e *core.RecordRequestEvent) error {
	return e.App.RunInTransaction(func(tx core.App) error {
		e.App = tx
		if err := e.Next(); err != nil {
			return err
		}
		return activity.Record(tx, e.Record.GetString("household"), e.Record.GetString("author"), ID, "note_created",
			activity.Ref{Collection: collection, ID: e.Record.Id}, "Ha publicado una nota en el tablón")
	})
}
