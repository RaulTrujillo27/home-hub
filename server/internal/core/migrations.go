package core

import (
	"github.com/pocketbase/pocketbase/core"

	"github.com/raultrujillo27/home-hub/server/internal/core/rules"
)

// usersReadRule: oneself or someone sharing a household (same-row aliases).
const usersReadRule = `id = @request.auth.id || (` +
	`@collection.memberships:hub_mine.user ?= @request.auth.id && ` +
	`@collection.memberships:hub_theirs.user ?= id && ` +
	`@collection.memberships:hub_theirs.household ?= @collection.memberships:hub_mine.household)`

func init() {
	core.AppMigrations.Register(coreUp, coreDown, "1795824000_core_collections.go")
}

func coreUp(app core.App) error {
	users, err := app.FindCollectionByNameOrId("users")
	if err != nil {
		return err
	}
	// Accounts are created only by the core routes; profile editing comes with
	// its own guarded rule (phase 6), so no API writes for now.
	users.CreateRule, users.UpdateRule, users.DeleteRule = nil, nil, nil
	users.Fields.Add(
		&core.DateField{Name: "birthday"},
		&core.JSONField{Name: "allergies", MaxSize: 4096},
		&core.JSONField{Name: "dislikes", MaxSize: 4096},
		&core.SelectField{Name: "platform_role", Values: []string{"admin", "user"}, MaxSelect: 1, Required: true},
	)
	if err := app.Save(users); err != nil {
		return err
	}

	households := core.NewBaseCollection("households")
	households.Fields.Add(
		&core.TextField{Name: "name", Required: true, Max: 100},
		&core.TextField{Name: "icon", Max: 32},
		&core.TextField{Name: "timezone", Required: true, Max: 64},
		&core.TextField{Name: "currency", Required: true, Pattern: `^[A-Z]{3}$`},
		&core.RelationField{Name: "created_by", CollectionId: users.Id, MaxSelect: 1},
	)
	addTimestamps(households)
	if err := app.Save(households); err != nil {
		return err
	}

	memberships := core.NewBaseCollection("memberships")
	memberships.ListRule = ptr(rules.Member("household"))
	memberships.ViewRule = memberships.ListRule
	memberships.Fields.Add(
		&core.RelationField{Name: "user", CollectionId: users.Id, Required: true, MaxSelect: 1, CascadeDelete: true},
		&core.RelationField{Name: "household", CollectionId: households.Id, Required: true, MaxSelect: 1, CascadeDelete: true},
		&core.SelectField{Name: "role", Values: []string{"owner", "member"}, Required: true, MaxSelect: 1},
		&core.TextField{Name: "nickname", Max: 50},
		&core.TextField{Name: "relation", Max: 50},
		&core.TextField{Name: "color", Pattern: `^#[0-9a-fA-F]{6}$`},
		&core.RelationField{Name: "added_by", CollectionId: users.Id, MaxSelect: 1},
		&core.AutodateField{Name: "joined_at", OnCreate: true},
	)
	memberships.AddIndex("idx_memberships_user_household", true, "user, household", "")
	if err := app.Save(memberships); err != nil {
		return err
	}
	// Read rules that query memberships can only be set once it exists.
	households.ListRule = ptr(rules.Member("id"))
	households.ViewRule = households.ListRule
	if err := app.Save(households); err != nil {
		return err
	}
	users.ListRule = ptr(usersReadRule)
	users.ViewRule = users.ListRule
	if err := app.Save(users); err != nil {
		return err
	}

	// household_codes and access_links: backend only (all rules null).
	codes := core.NewBaseCollection("household_codes")
	codes.Fields.Add(
		&core.TextField{Name: "code_hash", Required: true, Hidden: true},
		&core.RelationField{Name: "created_by", CollectionId: users.Id, Required: true, MaxSelect: 1},
		&core.DateField{Name: "expires_at", Required: true},
		&core.RelationField{Name: "used_by", CollectionId: users.Id, MaxSelect: 1},
		&core.DateField{Name: "used_at"},
		&core.RelationField{Name: "household", CollectionId: households.Id, MaxSelect: 1},
		&core.BoolField{Name: "revoked"},
	)
	codes.AddIndex("idx_household_codes_code_hash", true, "code_hash", "")
	addTimestamps(codes)
	if err := app.Save(codes); err != nil {
		return err
	}

	links := core.NewBaseCollection("access_links")
	links.Fields.Add(
		&core.RelationField{Name: "user", CollectionId: users.Id, Required: true, MaxSelect: 1, CascadeDelete: true},
		&core.TextField{Name: "token_hash", Required: true, Hidden: true},
		&core.RelationField{Name: "created_by", CollectionId: users.Id, Required: true, MaxSelect: 1},
		&core.DateField{Name: "expires_at", Required: true},
		&core.DateField{Name: "used_at"},
	)
	links.AddIndex("idx_access_links_token_hash", true, "token_hash", "")
	addTimestamps(links)
	return app.Save(links)
}

func coreDown(app core.App) error {
	for _, name := range []string{"access_links", "household_codes", "memberships", "households"} {
		c, err := app.FindCollectionByNameOrId(name)
		if err != nil {
			return err
		}
		if err := app.Delete(c); err != nil {
			return err
		}
	}
	users, err := app.FindCollectionByNameOrId("users")
	if err != nil {
		return err
	}
	for _, f := range []string{"birthday", "allergies", "dislikes", "platform_role"} {
		users.Fields.RemoveByName(f)
	}
	// Restore the owner-only defaults, but keep signup closed (createRule null).
	owner := ptr("id = @request.auth.id")
	users.ListRule, users.ViewRule, users.UpdateRule, users.DeleteRule = owner, owner, owner, owner
	return app.Save(users)
}

func addTimestamps(c *core.Collection) {
	c.Fields.Add(
		&core.AutodateField{Name: "created", OnCreate: true},
		&core.AutodateField{Name: "updated", OnCreate: true, OnUpdate: true},
	)
}

func ptr(s string) *string { return &s }
