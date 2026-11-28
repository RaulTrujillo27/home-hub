package core

import (
	"database/sql"
	"errors"
	"net/http"
	"time"

	"github.com/pocketbase/pocketbase/apis"
	"github.com/pocketbase/pocketbase/core"
)

// registerAccessLinkRoutes binds the emergency access routes (ARCHITECTURE §3.5):
//
//	POST /api/hub/admin/access-links/{userId}   platform admin
//	POST /api/hub/access {token}                public (rate limit of /api/hub/)
func registerAccessLinkRoutes(app core.App) {
	app.OnServe().BindFunc(func(se *core.ServeEvent) error {
		// Defense in depth for the access link: no page or API response lets the
		// browser send its URL as Referer to anyone.
		se.Router.BindFunc(func(e *core.RequestEvent) error {
			e.Response.Header().Set("Referrer-Policy", "no-referrer")
			return e.Next()
		})
		se.Router.POST("/api/hub/admin/access-links/{userId}", createAccessLinkHandler).BindFunc(requireUser)
		se.Router.POST("/api/hub/access", redeemAccessLinkHandler)
		return se.Next()
	})
}

func createAccessLinkHandler(e *core.RequestEvent) error {
	if !IsPlatformAdmin(e.Auth) {
		return apis.NewForbiddenError("Solo el admin de plataforma puede crear enlaces de acceso", nil)
	}
	link, expires, err := CreateAccessLink(e.App, e.Request.PathValue("userId"), e.Auth.Id)
	if errors.Is(err, sql.ErrNoRows) {
		return apis.NewNotFoundError("No existe ese usuario", nil)
	}
	if err != nil {
		return err
	}
	e.Response.Header().Set("Cache-Control", "no-store")
	return e.JSON(http.StatusOK, map[string]any{
		"link":      link,
		"expiresAt": expires.Format(time.RFC3339Nano),
	})
}

func redeemAccessLinkHandler(e *core.RequestEvent) error {
	var in struct {
		Token string `json:"token"`
	}
	if err := e.BindBody(&in); err != nil {
		return apis.NewBadRequestError(invalidAccessLink, nil)
	}
	user, err := RedeemAccessLink(e.App, in.Token)
	if err != nil {
		return err
	}
	e.Response.Header().Set("Cache-Control", "no-store")
	return apis.RecordAuthResponse(e, user, "accessLink", nil)
}
