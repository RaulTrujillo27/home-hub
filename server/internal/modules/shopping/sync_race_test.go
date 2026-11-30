package shopping_test

import (
	"reflect"
	"testing"

	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"

	"github.com/raultrujillo27/home-hub/server/internal/core/coretest"
)

// A create with the id of an item of another household answers exactly like
// a malformed id (#80): no record, no state, nothing logged, and the other
// house's item untouched.
func TestSyncCreateWithForeignIDLooksLikeInvalidID(t *testing.T) {
	w := shoppingWorld(t, true)
	a := newAPI(t, w)

	res := a.sync(coretest.HouseA, coretest.Alice,
		createOp("op-foreign-001", itemB, map[string]any{"name": "Robar id"}),
		createOp("op-foreign-002", "NOT-AN-ID", map[string]any{"name": "Robar id"}),
	)
	foreign, invalid := res[0], res[1]
	foreign.OpID, invalid.OpID = "", ""
	if !reflect.DeepEqual(foreign, invalid) {
		t.Fatalf("foreign id = %+v, invalid id = %+v", foreign, invalid)
	}
	wantStatus(t, "foreign id", res[0], "rejected")
	if n := a.count("shopping_sync_ops", dbx.HashExp{"item": itemB}); n != 0 {
		t.Fatalf("ops logged for the foreign id = %d", n)
	}
	if b := a.item(itemB); b == nil || b.GetString("household") != coretest.HouseB || b.GetString("name") != "Cosa de B" {
		t.Fatal("house B item changed")
	}
}

// Two requests with the same opId at once: the loser hits the unique index of
// shopping_sync_ops and answers already_applied, not 500 (#80). The race is
// simulated by logging the same opId inside the transaction right before the
// operation's own log entry.
func TestSyncConcurrentSameOpIDIsAlreadyApplied(t *testing.T) {
	w := shoppingWorld(t, true)
	const opID = "op-race-000001"
	w.Register = func(app core.App) error {
		if err := register(app); err != nil {
			return err
		}
		raced := false
		app.OnRecordCreate("shopping_sync_ops").BindFunc(func(e *core.RecordEvent) error {
			if raced || e.Record.GetString("op_id") != opID {
				return e.Next()
			}
			raced = true
			winner := core.NewRecord(e.Record.Collection())
			winner.Load(e.Record.FieldsData())
			winner.Id = ""
			if err := e.App.Save(winner); err != nil {
				return err
			}
			return e.Next()
		})
		return nil
	}
	a := newAPI(t, w)

	res := a.sync(coretest.HouseA, coretest.Alice, updateOp(opID, itemBreadA, 1, map[string]any{"name": "Pan integral"}))
	wantStatus(t, "racing op", res[0], "already_applied")
	if res[0].OpID != opID || res[0].Record["id"] != itemBreadA {
		t.Fatalf("result = %+v", res[0])
	}
	if n := a.count("shopping_sync_ops", dbx.HashExp{"op_id": opID}); n > 1 {
		t.Fatalf("ops with that id = %d", n)
	}
}
