package core

import (
	"github.com/pocketbase/pocketbase/core"

	"github.com/raultrujillo27/home-hub/server/internal/core/rules"
)

// activityReadRule (decision D4 in #4): every member of the household sees
// its core events (empty module_id) and the events of the modules enabled in
// that household; one alias checks household, module and enabled on the same
// household_modules row.
var activityReadRule = rules.Member("household") + ` && (module_id = "" || (` +
	`@collection.household_modules:hub_am.household ?= household && ` +
	`@collection.household_modules:hub_am.module_id ?= module_id && ` +
	`@collection.household_modules:hub_am.enabled ?= true))`

func init() {
	core.AppMigrations.Register(modulesUp, modulesDown, "1796083200_household_modules_activity.go")
}

// modulesUp creates household_modules and activity: read by members, written
// only by the backend (create/update/delete rules null).
func modulesUp(app core.App) error {
	households, err := app.FindCollectionByNameOrId("households")
	if err != nil {
		return err
	}
	users, err := app.FindCollectionByNameOrId("users")
	if err != nil {
		return err
	}

	hm := core.NewBaseCollection("household_modules")
	hm.ListRule = ptr(rules.Member("household"))
	hm.ViewRule = hm.ListRule
	hm.Fields.Add(
		&core.RelationField{Name: "household", CollectionId: households.Id, Required: true, MaxSelect: 1, CascadeDelete: true},
		&core.TextField{Name: "module_id", Required: true, Max: 32, Pattern: `^[a-z][a-z0-9-]{1,31}$`},
		&core.BoolField{Name: "enabled"},
		&core.JSONField{Name: "settings", MaxSize: 16384},
	)
	addTimestamps(hm)
	hm.AddIndex("idx_household_modules_household_module", true, "household, module_id", "")
	if err := app.Save(hm); err != nil {
		return err
	}

	act := core.NewBaseCollection("activity")
	act.ListRule = ptr(activityReadRule)
	act.ViewRule = act.ListRule
	act.Fields.Add(
		&core.RelationField{Name: "household", CollectionId: households.Id, Required: true, MaxSelect: 1, CascadeDelete: true},
		&core.RelationField{Name: "actor", CollectionId: users.Id, MaxSelect: 1},
		&core.TextField{Name: "module_id", Max: 32, Pattern: `^([a-z][a-z0-9-]{1,31})?$`},
		&core.TextField{Name: "action", Required: true, Max: 64, Pattern: `^[a-z][a-z0-9_]{1,63}$`},
		&core.TextField{Name: "ref_collection", Max: 64},
		&core.TextField{Name: "ref_id", Max: 64},
		&core.TextField{Name: "summary", Max: 200},
		&core.AutodateField{Name: "created", OnCreate: true},
	)
	act.AddIndex("idx_activity_household_created", false, "household, created", "")
	return app.Save(act)
}

func modulesDown(app core.App) error {
	for _, name := range []string{"activity", "household_modules"} {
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
