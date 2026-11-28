package core

import (
	"net/http"

	"github.com/pocketbase/pocketbase/apis"
	"github.com/pocketbase/pocketbase/core"
)

// registerHouseholdCodeRoutes binds the path B routes (ARCHITECTURE §3.4):
//
//	POST   /api/hub/admin/household-codes        admin (plain code returned once)
//	GET    /api/hub/admin/household-codes        admin
//	DELETE /api/hub/admin/household-codes/{id}   admin (revoke, idempotent)
//	POST   /api/hub/join                         public (rate limited by /api/hub/)
func registerHouseholdCodeRoutes(app core.App) {
	app.OnServe().BindFunc(func(se *core.ServeEvent) error {
		g := se.Router.Group("/api/hub/admin/household-codes")
		g.BindFunc(requireUser)
		g.POST("", createCodeHandler)
		g.GET("", listCodesHandler)
		g.DELETE("/{id}", revokeCodeHandler)
		se.Router.POST("/api/hub/join", joinHandler)
		return se.Next()
	})
}

func createCodeHandler(e *core.RequestEvent) error {
	var in struct {
		ExpiresInDays *int `json:"expiresInDays"`
	}
	if err := e.BindBody(&in); err != nil {
		return apis.NewBadRequestError("La petición no es válida", nil)
	}
	code, r, err := CreateHouseholdCode(e.App, e.Auth, in.ExpiresInDays)
	if err != nil {
		return err
	}
	return e.JSON(http.StatusOK, map[string]any{
		"id":        r.Id,
		"code":      code,
		"link":      AppLink(e.App) + "/join#" + code, // fragment: never sent to servers nor logged
		"expiresAt": r.GetString("expires_at"),
	})
}

func listCodesHandler(e *core.RequestEvent) error {
	codes, err := ListHouseholdCodes(e.App, e.Auth)
	if err != nil {
		return err
	}
	return e.JSON(http.StatusOK, codes)
}

func revokeCodeHandler(e *core.RequestEvent) error {
	if err := RevokeHouseholdCode(e.App, e.Auth, e.Request.PathValue("id")); err != nil {
		return err
	}
	return e.NoContent(http.StatusNoContent)
}

func joinHandler(e *core.RequestEvent) error {
	var in JoinInput
	if err := e.BindBody(&in); err != nil {
		return apis.NewBadRequestError("La petición no es válida", nil)
	}
	if err := Join(e.App, in); err != nil {
		return err
	}
	// No token and no account data: the app asks for an OTP next.
	return e.JSON(http.StatusOK, map[string]any{"ok": true})
}
