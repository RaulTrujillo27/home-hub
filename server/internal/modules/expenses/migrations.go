package expenses

import (
	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tools/types"

	"github.com/raultrujillo27/home-hub/server/internal/core/rules"
)

const (
	colCategories = "expense_categories"
	colEntries    = "expense_entries"
)

// textPattern: at least one non-blank character and no control characters
// (category names end up in activity summaries, which reject them).
const textPattern = `^[^\p{Cc}]*\S[^\p{Cc}]*$`

// Rules (all on top of rules.ModuleMember, so a disabled module blocks
// everything; any member may do everything, decision of the owner in #8):
//   - no record changes household;
//   - is_default ("Otros") is set only by the backend, never changes through
//     the API and that category cannot be deleted (D2);
//   - created_by and updated_by are set by the hooks, whatever the body says.
var (
	memberRule         = rules.ModuleMember("household", ID)
	sameHousehold      = ` && (@request.body.household:isset = false || @request.body.household = household)`
	categoryCreateRule = memberRule + ` && (@request.body.is_default:isset = false || @request.body.is_default = false)`
	categoryUpdateRule = memberRule + sameHousehold + ` && (@request.body.is_default:isset = false || @request.body.is_default = is_default)`
	categoryDeleteRule = memberRule + ` && is_default = false`
	entryUpdateRule    = memberRule + sameHousehold
)

func init() {
	core.AppMigrations.Register(collectionsUp, collectionsDown, "1796515200_expenses_collections.go")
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

	categories := core.NewBaseCollection(colCategories)
	categories.ListRule, categories.ViewRule = &memberRule, &memberRule
	categories.CreateRule, categories.UpdateRule, categories.DeleteRule = &categoryCreateRule, &categoryUpdateRule, &categoryDeleteRule
	categories.Fields.Add(
		household(),
		&core.TextField{Name: "name", Required: true, Max: MaxCategory, Pattern: textPattern},
		&core.TextField{Name: "icon", Max: 16},
		&core.NumberField{Name: "order", OnlyInt: true, Min: types.Pointer(0.0), Max: types.Pointer(10000.0)},
		&core.BoolField{Name: "is_default"},
		created(), updated(),
	)
	// Case-insensitive unique name per household: NOCASE only folds ASCII, so
	// the hook compares with full Unicode folding first (Spanish message).
	categories.AddIndex("idx_expense_categories_name", true, "household, name COLLATE NOCASE", "")
	// At most one default category per household, even under concurrency.
	categories.AddIndex("idx_expense_categories_default", true, "household", "is_default = TRUE")
	if err := app.Save(categories); err != nil {
		return err
	}

	entries := core.NewBaseCollection(colEntries)
	entries.ListRule, entries.ViewRule = &memberRule, &memberRule
	entries.CreateRule, entries.UpdateRule, entries.DeleteRule = &memberRule, &entryUpdateRule, &memberRule
	entries.Fields.Add(
		household(),
		// Integer cents, never float (CLAUDE.md rule 5).
		&core.NumberField{Name: "amount", Required: true, OnlyInt: true, Min: types.Pointer(1.0), Max: types.Pointer(float64(MaxAmount))},
		// UTC; months are computed in the household's timezone when reading.
		&core.DateField{Name: "date", Required: true},
		// Required. Through the API a category with entries cannot be deleted
		// (hook) until the module route moves them; the cascade only serves
		// deleting a whole household (otherwise the required reference would
		// block it).
		&core.RelationField{Name: "category", CollectionId: categories.Id, Required: true, MaxSelect: 1, CascadeDelete: true},
		&core.TextField{Name: "description", Required: true, Max: MaxDescription, Pattern: textPattern},
		user("paid_by"),
		user("created_by"),
		user("updated_by"),
		created(), updated(),
	)
	entries.AddIndex("idx_expense_entries_household_date", false, "household, date", "")
	entries.AddIndex("idx_expense_entries_category", false, "household, category", "")
	return app.Save(entries)
}

func collectionsDown(app core.App) error {
	for _, name := range []string{colEntries, colCategories} {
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
