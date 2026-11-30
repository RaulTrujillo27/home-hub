// Package expenses is the household expenses module (docs/modules/expenses.md):
// a log of what a household spends, by category, with a monthly and yearly
// report and a CSV export. It is not a debt tracker: nothing is split or
// settled. Categories and entries are read and written through PocketBase's
// records API, guarded by the rules in migrations.go and the hooks in
// hooks.go; the module routes add the report, the export and deleting a
// category while moving its entries.
package expenses

import (
	"github.com/pocketbase/pocketbase/core"
)

// ID is the module id.
const ID = "expenses"

// Limits. Amounts are integer cents of the household currency (D11).
const (
	MaxAmount      = 99_999_999 // 999.999,99
	MaxDescription = 120
	MaxCategory    = 40
	MinYear        = 2000
)

// DefaultCategory is a category every household starts with (D2 in #8).
type DefaultCategory struct {
	Name string
	Icon string
	// IsDefault marks "Otros": it cannot be deleted and receives the entries
	// of a deleted category unless another target is chosen.
	IsDefault bool
}

// DefaultCategories are seeded, in this order, when the module is enabled.
var DefaultCategories = []DefaultCategory{
	{Name: "Supermercado", Icon: "🛒"},
	{Name: "Vivienda", Icon: "🏠"},
	{Name: "Suministros", Icon: "💡"},
	{Name: "Transporte", Icon: "🚗"},
	{Name: "Restaurantes", Icon: "🍽️"},
	{Name: "Ocio", Icon: "🎉"},
	{Name: "Salud", Icon: "💊"},
	{Name: "Ropa", Icon: "👕"},
	{Name: "Regalos", Icon: "🎁"},
	{Name: "Otros", Icon: "📦", IsDefault: true},
}

// Module plugs expenses into cmd/hub/main.go. Importing the package registers
// its migration.
type Module struct{}

// ID implements modules.Module.
func (Module) ID() string { return ID }

// Dependencies implements modules.Module: expenses needs no other module.
func (Module) Dependencies() []string { return nil }

// Register implements modules.Module.
func (Module) Register(app core.App) error {
	app.OnRecordCreate("household_modules").BindFunc(ensureDefaultsOnEnable)
	app.OnRecordUpdate("household_modules").BindFunc(ensureDefaultsOnEnable)
	app.OnRecordValidate(colCategories).BindFunc(validateCategory)
	app.OnRecordValidate(colEntries).BindFunc(validateEntry)
	// Every delete path; the hook wraps the count and the delete in one
	// transaction (PocketBase opens its own only after OnRecordDelete).
	app.OnRecordDelete(colCategories).BindFunc(refuseDeleteUsedCategory)
	app.OnRecordCreateRequest(colEntries).BindFunc(createEntryRequest)
	app.OnRecordUpdateRequest(colEntries).BindFunc(updateEntryRequest)
	app.OnServe().BindFunc(bindRoutes)
	return nil
}
