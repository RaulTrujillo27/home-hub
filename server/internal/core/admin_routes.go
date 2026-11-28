package core

import (
	"net/http"

	"github.com/pocketbase/pocketbase/core"
)

// registerAdminRoutes binds the read-only admin panel lists (ARCHITECTURE §3.7):
//
//	GET /api/hub/admin/households   admin (every household with its members)
//	GET /api/hub/admin/users        admin (name, email, sign-up date, households)
//
// Responses carry emails, so they are never cached.
func registerAdminRoutes(app core.App) {
	app.OnServe().BindFunc(func(se *core.ServeEvent) error {
		g := se.Router.Group("/api/hub/admin")
		g.BindFunc(requireUser)
		g.GET("/households", adminHouseholdsHandler)
		g.GET("/users", adminUsersHandler)
		return se.Next()
	})
}

func adminHouseholdsHandler(e *core.RequestEvent) error {
	out, err := ListAdminHouseholds(e.App, e.Auth)
	if err != nil {
		return err
	}
	e.Response.Header().Set("Cache-Control", "no-store")
	return e.JSON(http.StatusOK, out)
}

func adminUsersHandler(e *core.RequestEvent) error {
	out, err := ListAdminUsers(e.App, e.Auth)
	if err != nil {
		return err
	}
	e.Response.Header().Set("Cache-Control", "no-store")
	return e.JSON(http.StatusOK, out)
}
