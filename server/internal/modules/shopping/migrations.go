package shopping

import (
	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tools/types"

	"github.com/raultrujillo27/home-hub/server/internal/core/rules"
)

const (
	colLists       = "shopping_lists"
	colItems       = "shopping_items"
	colOrder       = "shopping_category_order"
	colSuggestions = "shopping_suggestions"
	colOps         = "shopping_sync_ops"
)

// textPattern: at least one non-blank character and no control characters
// (names end up in activity summaries, which reject them).
const textPattern = `^[^\p{Cc}]*\S[^\p{Cc}]*$`

// Rules (all on top of rules.ModuleMember, so a disabled module blocks
// everything; D4 in #6: any member may do everything):
//   - lists: read and written through the records API; is_default is set only
//     by the backend, so the default list cannot be created, unset or deleted
//     (D3), and no list can change household;
//   - items, category order, suggestions and sync ops: read through the
//     records API (and realtime); written only by the backend (sync route,
//     module routes and shopping.Service), so the per-field versions used to
//     resolve conflicts cannot be bypassed.
var (
	memberRule     = rules.ModuleMember("household", ID)
	listCreateRule = memberRule + ` && (@request.body.is_default:isset = false || @request.body.is_default = false)`
	listUpdateRule = memberRule +
		` && (@request.body.household:isset = false || @request.body.household = household)` +
		` && (@request.body.is_default:isset = false || @request.body.is_default = is_default)`
	listDeleteRule = memberRule + ` && is_default = false`
)

func init() {
	core.AppMigrations.Register(collectionsUp, collectionsDown, "1796428800_shopping_collections.go")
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
	readOnly := func(c *core.Collection) {
		c.ListRule, c.ViewRule = &memberRule, &memberRule
		c.CreateRule, c.UpdateRule, c.DeleteRule = nil, nil, nil
	}

	lists := core.NewBaseCollection(colLists)
	lists.ListRule, lists.ViewRule = &memberRule, &memberRule
	lists.CreateRule, lists.UpdateRule, lists.DeleteRule = &listCreateRule, &listUpdateRule, &listDeleteRule
	lists.Fields.Add(
		household(),
		&core.TextField{Name: "name", Required: true, Max: 60, Pattern: textPattern},
		&core.BoolField{Name: "is_default"},
		&core.NumberField{Name: "position", OnlyInt: true, Min: types.Pointer(0.0), Max: types.Pointer(10000.0)},
		created(), updated(),
	)
	lists.AddIndex("idx_shopping_lists_household", false, "household, position", "")
	// At most one default list per household, even under concurrent creation.
	lists.AddIndex("idx_shopping_lists_default", true, "household", "is_default = TRUE")
	if err := app.Save(lists); err != nil {
		return err
	}

	items := core.NewBaseCollection(colItems)
	readOnly(items)
	items.Fields.Add(
		household(),
		&core.RelationField{Name: "list", CollectionId: lists.Id, Required: true, MaxSelect: 1, CascadeDelete: true},
		&core.TextField{Name: "name", Required: true, Max: MaxName, Pattern: textPattern},
		&core.NumberField{Name: "quantity", Min: types.Pointer(0.0), Max: types.Pointer(MaxQuantity)},
		&core.TextField{Name: "unit", Max: MaxUnit},
		&core.SelectField{Name: "category", Values: Categories, MaxSelect: 1},
		&core.TextField{Name: "note", Max: MaxNote},
		user("added_by"),
		&core.BoolField{Name: "checked"},
		user("checked_by"),
		&core.DateField{Name: "checked_at"},
		&core.SelectField{Name: "source", Values: []string{SourceManual, SourceRecipe}, Required: true, MaxSelect: 1},
		&core.TextField{Name: "source_ref", Max: 100},
		// rev: item revision, +1 on every applied change; versions: the rev
		// at which each field last changed (assigned by the server).
		&core.NumberField{Name: "rev", OnlyInt: true, Min: types.Pointer(0.0)},
		&core.JSONField{Name: "versions", MaxSize: 2000},
		created(), updated(),
	)
	items.AddIndex("idx_shopping_items_household", false, "household, list, checked", "")
	if err := app.Save(items); err != nil {
		return err
	}

	order := core.NewBaseCollection(colOrder)
	readOnly(order)
	order.Fields.Add(
		household(),
		&core.JSONField{Name: "order", Required: true, MaxSize: 1000},
		created(), updated(),
	)
	order.AddIndex("idx_shopping_category_order_household", true, "household", "")
	if err := app.Save(order); err != nil {
		return err
	}

	suggestions := core.NewBaseCollection(colSuggestions)
	readOnly(suggestions)
	suggestions.Fields.Add(
		household(),
		&core.TextField{Name: "name", Required: true, Max: MaxName},
		&core.TextField{Name: "name_key", Required: true, Max: MaxName},
		&core.SelectField{Name: "category", Values: Categories, MaxSelect: 1},
		&core.TextField{Name: "unit", Max: MaxUnit},
		&core.NumberField{Name: "uses", OnlyInt: true, Min: types.Pointer(0.0)},
		&core.DateField{Name: "last_used"},
		created(), updated(),
	)
	suggestions.AddIndex("idx_shopping_suggestions_key", true, "household, name_key", "")
	suggestions.AddIndex("idx_shopping_suggestions_uses", false, "household, uses", "")
	if err := app.Save(suggestions); err != nil {
		return err
	}

	ops := core.NewBaseCollection(colOps)
	readOnly(ops)
	ops.Fields.Add(
		household(),
		user("user"),
		&core.TextField{Name: "op_id", Required: true, Max: 64},
		&core.TextField{Name: "item", Max: 15},
		&core.SelectField{Name: "kind", Values: []string{opCreate, opUpdate, opDelete}, Required: true, MaxSelect: 1},
		created(),
	)
	ops.AddIndex("idx_shopping_sync_ops_op", true, "household, user, op_id", "")
	ops.AddIndex("idx_shopping_sync_ops_item", false, "household, item, kind", "")
	return app.Save(ops)
}

func collectionsDown(app core.App) error {
	for _, name := range []string{colOps, colSuggestions, colOrder, colItems, colLists} {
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
