package shopping

import (
	"database/sql"
	"errors"
	"fmt"
	"slices"

	"github.com/pocketbase/pocketbase/core"

	"github.com/raultrujillo27/home-hub/server/internal/core/activity"
)

// ensureDefaultOnEnable creates the default list, in the same transaction,
// when the module is enabled in a household (D3 in #6). Idempotent: enabling
// again or re-enabling never adds a second one.
func ensureDefaultOnEnable(e *core.RecordEvent) error {
	if err := e.Next(); err != nil {
		return err
	}
	if e.Record.GetString("module_id") != ID || !e.Record.GetBool("enabled") {
		return nil
	}
	_, err := ensureDefaultList(e.App, e.Record.GetString("household"))
	return err
}

// validateItemRecord is the safety net for every write of an item, whatever
// the path: the list belongs to the item's household, and household,
// added_by and source never change. The sync route and the Service check the
// same with user-facing messages first.
func validateItemRecord(e *core.RecordEvent) error {
	r := e.Record
	if !r.IsNew() {
		orig := r.Original()
		for _, f := range []string{"household", "added_by", "source"} {
			if orig.GetString(f) != r.GetString(f) {
				return fmt.Errorf("shopping: field %q of item %s cannot change", f, r.Id)
			}
		}
	}
	list, err := e.App.FindRecordById(colLists, r.GetString("list"))
	if errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("shopping: item %s points to a missing list", r.Id)
	}
	if err != nil {
		return err
	}
	if list.GetString("household") != r.GetString("household") {
		return fmt.Errorf("shopping: item %s points to a list of another household", r.Id)
	}
	return e.Next()
}

// validateOrderRecord keeps the stored category order a permutation of
// Categories.
func validateOrderRecord(e *core.RecordEvent) error {
	var order []string
	if err := e.Record.UnmarshalJSONField("order", &order); err != nil {
		return err
	}
	if !isCategoryPermutation(order) {
		return fmt.Errorf("shopping: invalid category order")
	}
	return e.Next()
}

func isCategoryPermutation(order []string) bool {
	if len(order) != len(Categories) {
		return false
	}
	seen := make(map[string]bool, len(order))
	for _, c := range order {
		if seen[c] || !slices.Contains(Categories, c) {
			return false
		}
		seen[c] = true
	}
	return true
}

// recordListCreated saves a new list and its "list_created" event in the same
// transaction (D5 in #6: only summarized facts).
func recordListCreated(e *core.RecordRequestEvent) error {
	return e.App.RunInTransaction(func(tx core.App) error {
		e.App = tx
		if err := e.Next(); err != nil {
			return err
		}
		return activity.Record(tx, e.Record.GetString("household"), authID(e.Auth), ID, "list_created",
			activity.Ref{Collection: colLists, ID: e.Record.Id}, fmt.Sprintf("Ha creado la lista «%s»", e.Record.GetString("name")))
	})
}

// recordListDeleted deletes a list (and, by cascade, its items) and saves the
// "list_deleted" event in the same transaction.
func recordListDeleted(e *core.RecordRequestEvent) error {
	return e.App.RunInTransaction(func(tx core.App) error {
		e.App = tx
		if err := e.Next(); err != nil {
			return err
		}
		return activity.Record(tx, e.Record.GetString("household"), authID(e.Auth), ID, "list_deleted",
			activity.Ref{Collection: colLists, ID: e.Record.Id}, fmt.Sprintf("Ha borrado la lista «%s»", e.Record.GetString("name")))
	})
}

func authID(auth *core.Record) string {
	if auth == nil {
		return ""
	}
	return auth.Id
}
