// Command hub starts the Hub Familiar server: PocketBase used as a framework,
// the core and every module, and the embedded web app.
package main

import (
	"fmt"
	"log"
	"os"
	// Embedded timezone database: households validate and use IANA zones
	// even where the system has no tzdata (#15).
	_ "time/tzdata"

	"github.com/pocketbase/pocketbase"
	"github.com/pocketbase/pocketbase/core"

	hubcore "github.com/raultrujillo27/home-hub/server/internal/core"
	"github.com/raultrujillo27/home-hub/server/internal/core/notify"
	"github.com/raultrujillo27/home-hub/server/internal/modules"
	"github.com/raultrujillo27/home-hub/server/internal/modules/assistant"
	"github.com/raultrujillo27/home-hub/server/internal/modules/board"
	"github.com/raultrujillo27/home-hub/server/internal/modules/calendar"
	"github.com/raultrujillo27/home-hub/server/internal/modules/chores"
	"github.com/raultrujillo27/home-hub/server/internal/modules/expenses"
	"github.com/raultrujillo27/home-hub/server/internal/modules/meals"
	"github.com/raultrujillo27/home-hub/server/internal/modules/shopping"
	"github.com/raultrujillo27/home-hub/server/internal/webui"
)

// registered is the single place where modules are plugged in (CLAUDE.md rule 4).
var registered = []modules.Module{
	assistant.Module{},
	board.Module{},
	calendar.Module{},
	chores.Module{},
	expenses.Module{},
	meals.Module{},
	shopping.Module{},
}

func main() {
	// `hub healthcheck [url]`: Docker health probe; handled before PocketBase
	// so it never opens pb_data.
	if len(os.Args) > 1 && os.Args[1] == "healthcheck" {
		if err := healthcheck(healthcheckURL(os.Args)); err != nil {
			fmt.Fprintln(os.Stderr, "healthcheck:", err)
			os.Exit(1)
		}
		return
	}
	// `hub vapid-keys`: new VAPID key pair for .env, to stdout only; handled
	// before PocketBase so it never opens pb_data.
	if len(os.Args) > 1 && os.Args[1] == "vapid-keys" {
		if err := notify.WriteVAPIDKeys(os.Stdout); err != nil {
			fmt.Fprintln(os.Stderr, "vapid-keys:", err)
			os.Exit(1)
		}
		return
	}

	app := pocketbase.New()

	// Core: importing the package registers its migrations; this binds its hooks.
	if err := hubcore.Register(app); err != nil {
		log.Fatal(err)
	}
	// SMTP_*, HUB_TRUSTED_PROXY_HEADER, backups (HUB_BACKUP_*, S3_*),
	// VAPID_* and HUB_ADMIN_EMAIL, applied on serve (after migrations).
	hubcore.ConfigureFromEnv(app, os.Getenv)
	// `hub access-link <email>`: emergency link printed to stdout only.
	app.RootCmd.AddCommand(hubcore.NewAccessLinkCommand(app))

	if err := modules.RegisterAll(app, registered); err != nil {
		log.Fatal(err)
	}

	app.OnServe().BindFunc(func(se *core.ServeEvent) error {
		// SPA: serve the embedded web, falling back to index.html for client
		// routes, with no-cache except for the hashed assets.
		se.Router.GET("/{path...}", webui.Handler(webui.FS()))
		return se.Next()
	})

	if err := app.Start(); err != nil {
		log.Fatal(err)
	}
}
