package notify

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"slices"
	"strings"

	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/apis"
	"github.com/pocketbase/pocketbase/core"
)

const (
	msgBadRequest      = "La petición no es válida"
	msgBadEndpoint     = "Ese servicio de avisos no está permitido."
	msgBadKeys         = "Las claves de la suscripción no son válidas."
	msgUnknownType     = "Ese tipo de aviso no existe."
	msgTypeUnavailable = "Ese tipo de aviso no está disponible en tus casas."
)

// bindRoutes binds the push routes (session required; per-person limit of
// /api/hub/, 30 per minute):
//
//	GET    /api/hub/push/config         { enabled, publicKey }
//	POST   /api/hub/push/subscriptions  upsert by endpoint (moves it to the caller)
//	DELETE /api/hub/push/subscriptions  only the caller's; idempotent
//	GET    /api/hub/push/preferences    catalog of the caller's modules
//	PUT    /api/hub/push/preferences    { "<type>": bool }
//	POST   /api/hub/push/test           test notice to the caller's devices
func bindRoutes(app core.App) {
	app.OnServe().BindFunc(func(se *core.ServeEvent) error {
		g := se.Router.Group("/api/hub/push")
		g.BindFunc(requireUser)
		g.GET("/config", configHandler)
		g.POST("/subscriptions", subscribeHandler)
		g.DELETE("/subscriptions", unsubscribeHandler)
		g.GET("/preferences", preferencesHandler)
		g.PUT("/preferences", setPreferencesHandler)
		g.POST("/test", testHandler)
		return se.Next()
	})
}

func requireUser(e *core.RequestEvent) error {
	if e.Auth == nil || e.Auth.Collection().Name != "users" {
		return apis.NewUnauthorizedError("Inicia sesión para continuar.", nil)
	}
	return e.Next()
}

func configHandler(e *core.RequestEvent) error {
	return e.JSON(http.StatusOK, map[string]any{"enabled": Enabled(e.App), "publicKey": publicKey(e.App)})
}

type subscriptionInput struct {
	Endpoint string `json:"endpoint"`
	Keys     struct {
		P256dh string `json:"p256dh"`
		Auth   string `json:"auth"`
	} `json:"keys"`
}

func subscribeHandler(e *core.RequestEvent) error {
	var in subscriptionInput
	if err := e.BindBody(&in); err != nil {
		return apis.NewBadRequestError(msgBadRequest, nil)
	}
	sub := Subscription{Endpoint: strings.TrimSpace(in.Endpoint), P256dh: strings.TrimSpace(in.Keys.P256dh), Auth: strings.TrimSpace(in.Keys.Auth)}
	if err := Subscribe(e.Request.Context(), e.App, e.Auth.Id, sub, deviceLabel(e.Request.UserAgent())); err != nil {
		return err
	}
	return e.NoContent(http.StatusNoContent)
}

func unsubscribeHandler(e *core.RequestEvent) error {
	var in struct {
		Endpoint string `json:"endpoint"`
	}
	if err := e.BindBody(&in); err != nil || in.Endpoint == "" {
		return apis.NewBadRequestError(msgBadRequest, nil)
	}
	if err := Unsubscribe(e.App, e.Auth.Id, in.Endpoint); err != nil {
		return err
	}
	return e.NoContent(http.StatusNoContent)
}

func preferencesHandler(e *core.RequestEvent) error {
	prefs, err := Preferences(e.App, e.Auth.Id)
	if err != nil {
		return err
	}
	return e.JSON(http.StatusOK, map[string]any{"types": prefs})
}

func setPreferencesHandler(e *core.RequestEvent) error {
	var in map[string]bool
	if err := e.BindBody(&in); err != nil {
		return apis.NewBadRequestError(msgBadRequest, nil)
	}
	prefs, err := SetPreferences(e.App, e.Auth.Id, in)
	if err != nil {
		return err
	}
	return e.JSON(http.StatusOK, map[string]any{"types": prefs})
}

func testHandler(e *core.RequestEvent) error {
	n, err := SendTest(e.App, e.Auth.Id)
	if err != nil {
		return err
	}
	return e.JSON(http.StatusOK, map[string]any{"sent": n})
}

// Subscribe saves sub for user (upsert by endpoint). An endpoint of another
// person (shared device, session switch) moves to user. Each person keeps at
// most maxSubsPerUser: the least recently refreshed ones go. The endpoint
// must be https on a known push service whose addresses are public (D4).
func Subscribe(ctx context.Context, app core.App, user string, sub Subscription, device string) error {
	r := rt(app)
	if !Enabled(app) {
		return apis.NewBadRequestError(msgDisabled, nil)
	}
	r.mu.RLock()
	allow, check := r.allowHost, r.checkHost
	r.mu.RUnlock()
	host, err := checkEndpoint(sub.Endpoint, allow)
	if err != nil {
		return apis.NewBadRequestError(msgBadEndpoint, nil)
	}
	if err := check(ctx, host); err != nil {
		return apis.NewBadRequestError(msgBadEndpoint, nil)
	}
	if !validKeys(sub.P256dh, sub.Auth) {
		return apis.NewBadRequestError(msgBadKeys, nil)
	}
	return app.RunInTransaction(func(tx core.App) error {
		rec, err := tx.FindFirstRecordByData(colSubscriptions, "endpoint", sub.Endpoint)
		if errors.Is(err, sql.ErrNoRows) {
			c, err := tx.FindCachedCollectionByNameOrId(colSubscriptions)
			if err != nil {
				return err
			}
			rec = core.NewRecord(c)
			rec.Set("endpoint", sub.Endpoint)
		} else if err != nil {
			return err
		}
		rec.Set("user", user)
		rec.Set("p256dh", sub.P256dh)
		rec.Set("auth", sub.Auth)
		rec.Set("device", device)
		if err := tx.Save(rec); err != nil {
			return err
		}
		mine, err := tx.FindRecordsByFilter(colSubscriptions, "user = {:u}", "-updated,-created", 0, 0, dbx.Params{"u": user})
		if err != nil {
			return err
		}
		for _, old := range mine[min(len(mine), maxSubsPerUser):] {
			if err := tx.Delete(old); err != nil {
				return err
			}
		}
		return nil
	})
}

// Unsubscribe deletes the subscription with this endpoint only if it belongs
// to user; otherwise (or if there is none) it does nothing.
func Unsubscribe(app core.App, user, endpoint string) error {
	rec, err := app.FindFirstRecordByFilter(colSubscriptions, "endpoint = {:e} && user = {:u}", dbx.Params{"e": endpoint, "u": user})
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	return app.Delete(rec)
}

// Preference is a notice type with the person's effective choice.
type Preference struct {
	Type    string `json:"type"`
	Module  string `json:"module"`
	Label   string `json:"label"`
	Enabled bool   `json:"enabled"`
}

// userModules returns the modules enabled in some household of user.
func userModules(app core.App, user string) ([]string, error) {
	var mods []string
	err := app.DB().NewQuery(`SELECT DISTINCT hm.[[module_id]] FROM {{household_modules}} hm
		INNER JOIN {{memberships}} m ON m.[[household]] = hm.[[household]]
		WHERE m.[[user]] = {:u} AND hm.[[enabled]] = TRUE`).Bind(dbx.Params{"u": user}).Column(&mods)
	return mods, err
}

// catalog returns the registered types of the modules user has.
func catalog(app core.App, user string) ([]Type, error) {
	mods, err := userModules(app, user)
	if err != nil {
		return nil, err
	}
	var out []Type
	for _, t := range rt(app).allTypes() {
		if slices.Contains(mods, t.Module) {
			out = append(out, t)
		}
	}
	return out, nil
}

// Preferences lists the types of the modules enabled in any household of
// user (D1: one choice per person for all their households) with the
// effective value.
func Preferences(app core.App, user string) ([]Preference, error) {
	types, err := catalog(app, user)
	if err != nil {
		return nil, err
	}
	out := make([]Preference, 0, len(types))
	for _, t := range types {
		on, err := preferenceEnabled(app, user, t)
		if err != nil {
			return nil, err
		}
		out = append(out, Preference{Type: t.ID, Module: t.Module, Label: t.Label, Enabled: on})
	}
	return out, nil
}

// SetPreferences saves the choices of user; every type must be in their
// catalog. All or nothing.
func SetPreferences(app core.App, user string, choices map[string]bool) ([]Preference, error) {
	types, err := catalog(app, user)
	if err != nil {
		return nil, err
	}
	for id := range choices {
		if _, ok := rt(app).typ(id); !ok {
			return nil, apis.NewBadRequestError(msgUnknownType, nil)
		}
		if !slices.ContainsFunc(types, func(t Type) bool { return t.ID == id }) {
			return nil, apis.NewBadRequestError(msgTypeUnavailable, nil)
		}
	}
	err = app.RunInTransaction(func(tx core.App) error {
		for id, on := range choices {
			rec, err := tx.FindFirstRecordByFilter(colPreferences, "user = {:u} && type = {:t}", dbx.Params{"u": user, "t": id})
			if errors.Is(err, sql.ErrNoRows) {
				c, err := tx.FindCachedCollectionByNameOrId(colPreferences)
				if err != nil {
					return err
				}
				rec = core.NewRecord(c)
				rec.Set("user", user)
				rec.Set("type", id)
			} else if err != nil {
				return err
			}
			rec.Set("enabled", on)
			if err := tx.Save(rec); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return Preferences(app, user)
}

// deviceLabel derives a short label ("Chrome · Android") from the User-Agent.
func deviceLabel(ua string) string {
	has := func(s ...string) bool {
		return slices.ContainsFunc(s, func(x string) bool { return strings.Contains(ua, x) })
	}
	var browser, os string
	switch {
	case has("Edg/", "EdgA/", "EdgiOS/"):
		browser = "Edge"
	case has("SamsungBrowser/"):
		browser = "Samsung Internet"
	case has("Firefox/", "FxiOS/"):
		browser = "Firefox"
	case has("Chrome/", "CriOS/"):
		browser = "Chrome"
	case has("Safari/"):
		browser = "Safari"
	}
	switch {
	case has("Android"):
		os = "Android"
	case has("iPhone", "iPad", "iPod"):
		os = "iOS"
	case has("Windows"):
		os = "Windows"
	case has("CrOS"):
		os = "ChromeOS"
	case has("Macintosh", "Mac OS X"):
		os = "macOS"
	case has("Linux"):
		os = "Linux"
	}
	switch {
	case browser != "" && os != "":
		return browser + " · " + os
	case browser != "" || os != "":
		return browser + os
	}
	return "Dispositivo"
}
