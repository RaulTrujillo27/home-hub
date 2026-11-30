package meals

import (
	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tools/types"

	"github.com/raultrujillo27/home-hub/server/internal/core/rules"
)

const (
	colRecipes = "meals_recipes"
	colEntries = "meals_menu_entries"
)

// textPattern: at least one non-blank character and no control characters.
const textPattern = `^[^\p{Cc}]*\S[^\p{Cc}]*$`

// Rules (all on top of rules.ModuleMember, so a disabled module blocks
// everything, the photo included): any member creates, edits and deletes
// recipes and dishes (D6); nothing changes household; created_by/updated_by
// are set by the hooks whatever the body says; a dish only points to a
// recipe of its own household (hook).
var (
	memberRule = rules.ModuleMember("household", ID)
	updateRule = memberRule + ` && (@request.body.household:isset = false || @request.body.household = household)`
)

func init() {
	core.AppMigrations.Register(collectionsUp, collectionsDown, "1796688000_meals_collections.go")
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
	setRules := func(c *core.Collection) {
		c.ListRule, c.ViewRule, c.CreateRule, c.DeleteRule = &memberRule, &memberRule, &memberRule, &memberRule
		c.UpdateRule = &updateRule
	}

	recipes := core.NewBaseCollection(colRecipes)
	setRules(recipes)
	recipes.Fields.Add(
		household(),
		&core.TextField{Name: "title", Required: true, Max: MaxTitle, Pattern: textPattern},
		// D1: one protected photo (downloaded only with a file token of
		// someone who can view the recipe), type checked by content.
		&core.FileField{Name: "photo", MaxSelect: 1, MaxSize: MaxPhotoBytes, MimeTypes: photoTypes, Thumbs: photoThumbs, Protected: true},
		&core.NumberField{Name: "servings", Required: true, OnlyInt: true, Min: types.Pointer(1.0), Max: types.Pointer(float64(MaxServings))},
		&core.NumberField{Name: "total_minutes", OnlyInt: true, Min: types.Pointer(0.0), Max: types.Pointer(float64(MaxMinutes))},
		// D2: [{text, quantity, unit, name}], normalized by the hook.
		&core.JSONField{Name: "ingredients", MaxSize: 256 << 10},
		// ["paso", …] and D9: ["etiqueta", …], normalized by the hook.
		&core.JSONField{Name: "steps", MaxSize: 1 << 20},
		&core.JSONField{Name: "tags", MaxSize: 4000},
		&core.TextField{Name: "source_url", Max: MaxSourceURL},
		user("created_by"),
		user("updated_by"),
		created(), updated(),
	)
	recipes.AddIndex("idx_meals_recipes_household", false, "household, title", "")
	if err := app.Save(recipes); err != nil {
		return err
	}

	entries := core.NewBaseCollection(colEntries)
	setRules(entries)
	entries.Fields.Add(
		household(),
		// 12:00 of the household-local day, in UTC.
		&core.DateField{Name: "day", Required: true},
		&core.SelectField{Name: "slot", Required: true, MaxSelect: 1, Values: []string{SlotLunch, SlotDinner}},
		&core.NumberField{Name: "position", OnlyInt: true, Min: types.Pointer(0.0), Max: types.Pointer(float64(MaxDishes - 1))},
		// A recipe of the same household (hook) or a free text. Deleting the
		// recipe turns the dish into text (D14, hook): no cascade.
		&core.RelationField{Name: "recipe", CollectionId: recipes.Id, MaxSelect: 1},
		&core.TextField{Name: "text", Max: MaxDishText},
		&core.NumberField{Name: "servings", OnlyInt: true, Min: types.Pointer(0.0), Max: types.Pointer(float64(MaxServings))},
		user("created_by"),
		user("updated_by"),
		created(), updated(),
	)
	entries.AddIndex("idx_meals_menu_entries_household_day", false, "household, day, slot, position", "")
	entries.AddIndex("idx_meals_menu_entries_recipe", false, "recipe", "")
	return app.Save(entries)
}

func collectionsDown(app core.App) error {
	for _, name := range []string{colEntries, colRecipes} {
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
