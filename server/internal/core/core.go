// Package core holds the platform core: identity, households and memberships.
// Importing it registers the core migrations; Register binds its hooks.
package core

import (
	"github.com/pocketbase/pocketbase/core"

	"github.com/raultrujillo27/home-hub/server/internal/core/notify"
)

// Register binds the core hooks. Call it once from cmd/hub/main.go.
func Register(app core.App) error {
	// platform_role defaults to "user" (select fields have no default).
	app.OnRecordCreate("users").BindFunc(func(e *core.RecordEvent) error {
		if e.Record.GetString("platform_role") == "" {
			e.Record.Set("platform_role", "user")
		}
		return e.Next()
	})
	registerAuthHooks(app)
	registerProfileHooks(app)
	registerHouseholdRoutes(app)
	registerHouseholdCodeRoutes(app)
	registerAccessLinkRoutes(app)
	registerAdminRoutes(app)
	registerPrivateAdminGuard(app)
	registerInstallerGuard(app)
	// Push notifications (E8): routes, outbox worker and cron.
	notify.Register(app)
	return nil
}
