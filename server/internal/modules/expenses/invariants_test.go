package expenses_test

import (
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/tools/router"

	"github.com/raultrujillo27/home-hub/server/internal/core/coretest"
)

// wantBadRequest fails unless err is a 400 ApiError whose message contains msg.
func wantBadRequest(t *testing.T, err error, msg string) {
	t.Helper()
	var apiErr *router.ApiError
	if !errors.As(err, &apiErr) || apiErr.Status != http.StatusBadRequest || !strings.Contains(apiErr.Message, msg) {
		t.Fatalf("err = %v, want 400 %q", err, msg)
	}
}

// Deleting a category never deletes an entry, whatever the path: the "has
// entries" check runs inside the delete transaction (#90), so even a delete
// that skips the records API request hooks (or races with a new entry) is
// refused instead of cascading to the entries.
func TestDeleteCategoryNeverDeletesEntries(t *testing.T) {
	w := expensesWorld(t, true)
	a := newAPI(t, w)

	category := a.record("expense_categories", catSuperA)
	wantBadRequest(t, a.app.Delete(category), "La categoría tiene gastos")
	if a.record("expense_categories", catSuperA) == nil {
		t.Fatal("category deleted")
	}
	for _, id := range []string{entryA1, entryA3} {
		if a.record("expense_entries", id) == nil {
			t.Fatalf("entry %s deleted", id)
		}
	}
	if n := a.count("expense_entries", nil); n != 4 {
		t.Fatalf("entries = %d, want 4", n)
	}
}

// The model-level invariants (household and created_by of an entry, household
// of a category) are expected errors: 400 with a Spanish message, not 500
// (#90).
func TestModelInvariantsAreBadRequests(t *testing.T) {
	w := expensesWorld(t, true)
	a := newAPI(t, w)

	for _, c := range []struct{ field, value string }{
		{"household", coretest.HouseB},
		{"created_by", coretest.Carol},
	} {
		entry := a.record("expense_entries", entryA1)
		entry.Set(c.field, c.value)
		if c.field == "household" {
			entry.Set("category", catSuperB)
		}
		wantBadRequest(t, a.app.Save(entry), "no se puede cambiar")
	}

	category := a.record("expense_categories", catOcioA)
	category.Set("household", coretest.HouseB)
	wantBadRequest(t, a.app.Save(category), "no se puede cambiar")

	if a.record("expense_entries", entryA1).GetString("household") != coretest.HouseA ||
		a.record("expense_entries", entryA1).GetString("created_by") != coretest.Alice ||
		a.record("expense_categories", catOcioA).GetString("household") != coretest.HouseA {
		t.Fatal("data changed")
	}
	if n := a.count("expense_entries", dbx.HashExp{"household": coretest.HouseB}); n != 1 {
		t.Fatalf("entries in B = %d, want 1", n)
	}
}
