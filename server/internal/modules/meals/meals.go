// Package meals is the weekly menu and recipes module (docs/modules/meals.md):
// the household's recipe book (photo, servings, ingredients, steps, tags),
// the weekly menu (lunch and dinner, up to 4 dishes each, a recipe or a free
// text) and "send to the shopping list" (scaled and aggregated ingredients).
// Recipes and menu entries are written through PocketBase's records API,
// guarded by the rules in migrations.go and the hooks in hooks.go; the module
// routes copy a week, preview and send the shopping and suggest tags.
//
// It depends on shopping and uses only its public shopping.Service.
package meals

import (
	"github.com/pocketbase/pocketbase/core"

	"github.com/raultrujillo27/home-hub/server/internal/modules/shopping"
)

// ID is the module id.
const ID = "meals"

// Limits.
const (
	MaxTitle      = 100
	MaxServings   = 50
	MaxMinutes    = 1440
	MaxSteps      = 50
	MaxStep       = 2000
	MaxTags       = 10
	MaxTag        = 30
	MaxSourceURL  = 2000
	MaxPhotoBytes = 5 << 20
	// MaxDishText is the length of a free-text dish ("Sobras").
	MaxDishText = 60
	// MaxDishes is the most dishes per meal (lunch or dinner of a day).
	MaxDishes = 4
	// MaxRangeDays is the longest "send to shopping" range, both ends included.
	MaxRangeDays = 14
	// MaxSendItems is the most products sent at once (shopping.Service limit).
	MaxSendItems = 100
)

// Meals of a day (D7).
const (
	SlotLunch  = "lunch"
	SlotDinner = "dinner"
)

// photoTypes are the accepted photo types, checked by content.
var photoTypes = []string{"image/jpeg", "image/png", "image/webp"}

// Thumbnails generated on demand: list (cropped square) and detail.
var photoThumbs = []string{"200x200", "800x0"}

// Module plugs meals into cmd/hub/main.go. Importing the package registers
// its migration.
type Module struct{}

// ID implements modules.Module.
func (Module) ID() string { return ID }

// Dependencies implements modules.Module: meals sends ingredients to the
// shopping list through shopping.Service.
func (Module) Dependencies() []string { return []string{shopping.ID} }

// Register implements modules.Module.
func (Module) Register(app core.App) error {
	app.OnRecordValidate(colRecipes).BindFunc(validateRecipe)
	app.OnRecordValidate(colEntries).BindFunc(validateEntry)
	app.OnRecordCreateRequest(colRecipes).BindFunc(createRecipeRequest)
	app.OnRecordUpdateRequest(colRecipes).BindFunc(updateRequest)
	app.OnRecordCreateRequest(colEntries).BindFunc(createEntryRequest)
	app.OnRecordUpdateRequest(colEntries).BindFunc(updateEntryRequest)
	// D14: dishes of a deleted recipe become free text, whatever the path.
	app.OnRecordDelete(colRecipes).BindFunc(recipeDeleted)
	app.OnServe().BindFunc(bindRoutes)
	return nil
}
