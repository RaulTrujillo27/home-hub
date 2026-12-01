package notify

import (
	"github.com/pocketbase/pocketbase/core"
)

// The three push collections belong to a person, not to a household: a
// reasoned exception to rule 2 (analysis §2 in #10). It is compensated by
// owner-only read rules, writes only through the backend, and the membership
// filter of Publish and Dispatch.
const (
	colSubscriptions = "push_subscriptions"
	colPreferences   = "push_preferences"
	colDeliveries    = "push_deliveries"
)

// ownerRule: only the person the record belongs to.
const ownerRule = `@request.auth.id != "" && user = @request.auth.id`

// Field limits.
const (
	maxEndpoint = 1024
	maxTypeID   = 96
	maxKey      = 200
	maxGroup    = 200
)

const typeIDPattern = `^[a-z][a-z0-9-]{1,31}\.[a-z][a-z0-9_]{1,63}$`

func init() {
	core.AppMigrations.Register(pushUp, pushDown, "1796860800_push_notifications.go")
}

func pushUp(app core.App) error {
	users, err := app.FindCollectionByNameOrId("users")
	if err != nil {
		return err
	}
	households, err := app.FindCollectionByNameOrId("households")
	if err != nil {
		return err
	}
	owner := ownerRule

	// Written only by the /api/hub/push routes (D3): the endpoint can move to
	// another person and is validated against the push services allowlist.
	subs := core.NewBaseCollection(colSubscriptions)
	subs.ListRule, subs.ViewRule = &owner, &owner
	subs.Fields.Add(
		&core.RelationField{Name: "user", CollectionId: users.Id, Required: true, MaxSelect: 1, CascadeDelete: true},
		&core.TextField{Name: "endpoint", Required: true, Max: maxEndpoint, Pattern: `^https://`},
		&core.TextField{Name: "p256dh", Required: true, Max: 200, Hidden: true},
		&core.TextField{Name: "auth", Required: true, Max: 100, Hidden: true},
		&core.TextField{Name: "device", Max: 60},
		&core.DateField{Name: "last_ok"},
	)
	addTimestamps(subs)
	subs.AddIndex("idx_push_subscriptions_endpoint", true, "endpoint", "")
	subs.AddIndex("idx_push_subscriptions_user", false, "user", "")
	if err := app.Save(subs); err != nil {
		return err
	}

	// Without a row the type's default applies; written only by the route.
	prefs := core.NewBaseCollection(colPreferences)
	prefs.ListRule, prefs.ViewRule = &owner, &owner
	prefs.Fields.Add(
		&core.RelationField{Name: "user", CollectionId: users.Id, Required: true, MaxSelect: 1, CascadeDelete: true},
		&core.TextField{Name: "type", Required: true, Max: maxTypeID, Pattern: typeIDPattern},
		&core.BoolField{Name: "enabled"},
	)
	addTimestamps(prefs)
	prefs.AddIndex("idx_push_preferences_user_type", true, "user, type", "")
	if err := app.Save(prefs); err != nil {
		return err
	}

	// Outbox, sent log (the unique user+type+key gives idempotency) and
	// accumulator of grouped notices (one pending row per user+household+type+group).
	// Backend only: every rule is null.
	dl := core.NewBaseCollection(colDeliveries)
	dl.Fields.Add(
		&core.RelationField{Name: "user", CollectionId: users.Id, Required: true, MaxSelect: 1, CascadeDelete: true},
		&core.RelationField{Name: "household", CollectionId: households.Id, Required: true, MaxSelect: 1, CascadeDelete: true},
		&core.TextField{Name: "type", Required: true, Max: maxTypeID, Pattern: typeIDPattern},
		&core.TextField{Name: "key", Required: true, Max: maxKey},
		&core.JSONField{Name: "payload", MaxSize: maxPayload},
		&core.TextField{Name: "group", Max: maxGroup},
		&core.NumberField{Name: "count", OnlyInt: true, Min: ptrF(0)},
		&core.JSONField{Name: "actors", MaxSize: 4096},
		&core.TextField{Name: "urgency", Max: 10},
		&core.TextField{Name: "topic", Max: 32},
		&core.DateField{Name: "not_before", Required: true},
		&core.DateField{Name: "expires_at", Required: true},
		&core.SelectField{Name: "status", Required: true, MaxSelect: 1, Values: []string{StatusPending, StatusSending, StatusSent, StatusFailed, StatusSkipped}},
		&core.NumberField{Name: "attempts", OnlyInt: true, Min: ptrF(0)},
		&core.DateField{Name: "sent_at"},
	)
	addTimestamps(dl)
	dl.AddIndex("idx_push_deliveries_user_type_key", true, "user, type, `key`", "")
	dl.AddIndex("idx_push_deliveries_pending_group", true, "user, household, type, `group`", "status = 'pending' AND `group` != ''")
	dl.AddIndex("idx_push_deliveries_status_not_before", false, "status, not_before", "")
	dl.AddIndex("idx_push_deliveries_created", false, "created", "")
	return app.Save(dl)
}

func pushDown(app core.App) error {
	for _, name := range []string{colDeliveries, colPreferences, colSubscriptions} {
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

func addTimestamps(c *core.Collection) {
	c.Fields.Add(
		&core.AutodateField{Name: "created", OnCreate: true},
		&core.AutodateField{Name: "updated", OnCreate: true, OnUpdate: true},
	)
}

func ptrF(f float64) *float64 { return &f }
