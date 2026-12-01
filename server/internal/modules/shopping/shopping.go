// Package shopping is the shopping list module (docs/modules/shopping.md):
// lists and items shared by a household, written through an idempotent sync
// route so that offline clients never lose or duplicate changes. Reads go
// through PocketBase's records API and realtime, guarded by the rules in
// migrations.go. Other modules may only use the public Service.
package shopping

import (
	"github.com/pocketbase/pocketbase/core"
)

// ID is the module id.
const ID = "shopping"

// Categories is the fixed set of categories (D2 in #6), in the default order.
// Each household may reorder them (shopping_category_order); the web shows
// the Spanish labels.
var Categories = []string{"fruit_veg", "meat_fish", "dairy_eggs", "bakery", "pantry", "frozen", "drinks", "cleaning", "hygiene", "other"}

// Item sources.
const (
	SourceManual = "manual"
	SourceRecipe = "recipe"
)

// Field limits.
const (
	MaxName     = 100
	MaxUnit     = 20
	MaxNote     = 300
	MaxQuantity = 99999.0
	// DefaultListName is the name of the list every household starts with.
	DefaultListName = "Súper"
)

// Module plugs shopping into cmd/hub/main.go. Importing the package registers
// its migration.
type Module struct{}

// ID implements modules.Module.
func (Module) ID() string { return ID }

// Dependencies implements modules.Module: shopping needs no other module.
func (Module) Dependencies() []string { return nil }

// Register implements modules.Module.
func (Module) Register(app core.App) error {
	app.OnRecordCreate("household_modules").BindFunc(ensureDefaultOnEnable)
	app.OnRecordUpdate("household_modules").BindFunc(ensureDefaultOnEnable)
	app.OnRecordValidate(colItems).BindFunc(validateItemRecord)
	app.OnRecordValidate(colOrder).BindFunc(validateOrderRecord)
	app.OnRecordCreateRequest(colLists).BindFunc(recordListCreated)
	app.OnRecordDeleteRequest(colLists).BindFunc(recordListDeleted)
	app.OnServe().BindFunc(bindRoutes)
	return registerPush(app)
}
