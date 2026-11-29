// Command hub starts the Hub Familiar server: PocketBase used as a framework,
// the core and every module, and the embedded web app.
package main

import (
	"log"
	"os"

	"github.com/pocketbase/pocketbase"
	"github.com/pocketbase/pocketbase/core"

	hubcore "github.com/raultrujillo27/home-hub/server/internal/core"
	"github.com/raultrujillo27/home-hub/server/internal/modules"
	"github.com/raultrujillo27/home-hub/server/internal/modules/board"
	"github.com/raultrujillo27/home-hub/server/internal/webui"
)

// registered is the single place where modules are plugged in (CLAUDE.md rule 4).
var registered = []modules.Module{
	board.Module{},
}

func main() {
	app := pocketbase.New()

	// Core: importing the package registers its migrations; this binds its hooks.
	if err := hubcore.Register(app); err != nil {
		log.Fatal(err)
	}
	// SMTP_* and HUB_ADMIN_EMAIL, applied on serve (after migrations).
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
