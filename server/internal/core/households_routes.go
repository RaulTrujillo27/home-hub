package core

import (
	"net/http"

	"github.com/pocketbase/pocketbase/apis"
	"github.com/pocketbase/pocketbase/core"
)

// welcomeFailed is shown to whoever adds a member when the email could not be
// sent; technical details are never returned.
const welcomeFailed = "No se pudo enviar el correo de bienvenida. Comparte el enlace con esa persona por otro medio."

// registerHouseholdRoutes binds the household routes (ARCHITECTURE §3.3):
//
//	POST   /api/hub/households                              admin
//	PATCH  /api/hub/households/{id}                         admin or owner (name, icon, timezone, currency)
//	PATCH  /api/hub/households/{id}/profile                 the member themself (nickname, relation, color)
//	POST   /api/hub/households/{id}/members                 admin or owner
//	DELETE /api/hub/households/{id}/members/{userId}        admin or owner; any member for their own id (leave)
//	PATCH  /api/hub/households/{id}/members/{userId}/role   admin
//	GET    /api/hub/households/{id}/modules                 members and admin (registered modules + state)
//	PUT    /api/hub/households/{id}/modules/{moduleId}      admin or owner ({ enabled })
func registerHouseholdRoutes(app core.App) {
	app.OnServe().BindFunc(func(se *core.ServeEvent) error {
		g := se.Router.Group("/api/hub/households")
		g.BindFunc(requireUser)
		g.POST("", createHouseholdHandler)
		g.PATCH("/{id}", updateHouseholdHandler)
		g.PATCH("/{id}/profile", updateProfileHandler)
		g.POST("/{id}/members", addMemberHandler)
		g.DELETE("/{id}/members/{userId}", removeMemberHandler)
		g.PATCH("/{id}/members/{userId}/role", setRoleHandler)
		g.GET("/{id}/modules", listModulesHandler)
		g.PUT("/{id}/modules/{moduleId}", setModuleHandler)
		return se.Next()
	})
}

func requireUser(e *core.RequestEvent) error {
	if e.Auth == nil || e.Auth.Collection().Name != "users" {
		return apis.NewUnauthorizedError("Inicia sesión para continuar.", nil)
	}
	return e.Next()
}

func createHouseholdHandler(e *core.RequestEvent) error {
	var in HouseholdInput
	if err := e.BindBody(&in); err != nil {
		return apis.NewBadRequestError("La petición no es válida", nil)
	}
	h, err := CreateHousehold(e.App, e.Auth, in)
	if err != nil {
		return err
	}
	return e.JSON(http.StatusOK, h)
}

func addMemberHandler(e *core.RequestEvent) error {
	household, err := AuthorizeManage(e.App, e.Auth, e.Request.PathValue("id"))
	if err != nil {
		return err
	}
	var in struct {
		Email string `json:"email"`
		Name  string `json:"name"`
	}
	if err := e.BindBody(&in); err != nil {
		return apis.NewBadRequestError("La petición no es válida", nil)
	}
	m, user, err := AddMember(e.App, household, e.Auth, in.Email, in.Name)
	if err != nil {
		return err
	}
	link := AppLink(e.App)
	res := map[string]any{"membership": m, "link": link, "emailSent": true}
	if err := SendWelcome(e.App, household, e.Auth, user, link); err != nil {
		// The membership stays; report it to the caller. Log ids only: SMTP
		// errors may echo the recipient address.
		e.App.Logger().Warn("Fallo al enviar el correo de bienvenida", "householdId", household.Id, "userId", user.Id)
		res["emailSent"], res["message"] = false, welcomeFailed
	}
	return e.JSON(http.StatusOK, res)
}

func removeMemberHandler(e *core.RequestEvent) error {
	userID := e.Request.PathValue("userId")
	household, err := AuthorizeRemoveMember(e.App, e.Auth, e.Request.PathValue("id"), userID)
	if err != nil {
		return err
	}
	if err := RemoveMember(e.App, household, e.Auth, userID); err != nil {
		return err
	}
	return e.NoContent(http.StatusNoContent)
}

func setRoleHandler(e *core.RequestEvent) error {
	var in struct {
		Role string `json:"role"`
	}
	if err := e.BindBody(&in); err != nil {
		return apis.NewBadRequestError("La petición no es válida", nil)
	}
	m, err := SetMemberRole(e.App, e.Auth, e.Request.PathValue("id"), e.Request.PathValue("userId"), in.Role)
	if err != nil {
		return err
	}
	return e.JSON(http.StatusOK, m)
}

func updateHouseholdHandler(e *core.RequestEvent) error {
	household, err := AuthorizeManage(e.App, e.Auth, e.Request.PathValue("id"))
	if err != nil {
		return err
	}
	var in HouseholdPatch
	if err := e.BindBody(&in); err != nil {
		return apis.NewBadRequestError("La petición no es válida", nil)
	}
	h, err := UpdateHousehold(e.App, household, in)
	if err != nil {
		return err
	}
	return e.JSON(http.StatusOK, h)
}

func updateProfileHandler(e *core.RequestEvent) error {
	var in MemberProfilePatch
	if err := e.BindBody(&in); err != nil {
		return apis.NewBadRequestError("La petición no es válida", nil)
	}
	m, err := UpdateMemberProfile(e.App, e.Auth, e.Request.PathValue("id"), in)
	if err != nil {
		return err
	}
	return e.JSON(http.StatusOK, m)
}

func listModulesHandler(e *core.RequestEvent) error {
	id := e.Request.PathValue("id")
	if err := AuthorizeRead(e.App, e.Auth, id); err != nil {
		return err
	}
	return modulesResponse(e, id)
}

func setModuleHandler(e *core.RequestEvent) error {
	household, err := AuthorizeManage(e.App, e.Auth, e.Request.PathValue("id"))
	if err != nil {
		return err
	}
	var in struct {
		Enabled *bool `json:"enabled"`
	}
	if err := e.BindBody(&in); err != nil || in.Enabled == nil {
		return apis.NewBadRequestError("La petición no es válida: indica enabled (true o false)", nil)
	}
	if err := SetHouseholdModule(e.App, household, e.Auth, e.Request.PathValue("moduleId"), *in.Enabled); err != nil {
		return err
	}
	return modulesResponse(e, household.Id)
}

// modulesResponse answers { "items": [HouseholdModule...] }.
func modulesResponse(e *core.RequestEvent, householdID string) error {
	items, err := ListHouseholdModules(e.App, householdID)
	if err != nil {
		return err
	}
	return e.JSON(http.StatusOK, map[string]any{"items": items})
}
