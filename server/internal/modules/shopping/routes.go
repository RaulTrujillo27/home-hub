package shopping

import (
	"net/http"

	"github.com/pocketbase/pocketbase/apis"
	"github.com/pocketbase/pocketbase/core"

	"github.com/raultrujillo27/home-hub/server/internal/modules"
)

const msgBadRequest = "La petición no es válida."

// bindRoutes mounts /api/m/shopping/households/{householdId}/...; the group
// already answers 401/403 (session, membership, module enabled). Handlers are
// thin: the logic lives in sync.go and service.go.
func bindRoutes(se *core.ServeEvent) error {
	g := modules.Routes(se, ID)
	g.POST("/sync", handleSync)
	g.POST("/lists/{listId}/clear-checked", handleClearChecked)
	g.GET("/suggestions", handleSuggestions)
	g.DELETE("/suggestions/{suggestionId}", handleDeleteSuggestion)
	g.PUT("/category-order", handleCategoryOrder)
	return se.Next()
}

func handleSync(e *core.RequestEvent) error {
	var body struct {
		Ops []SyncOp `json:"ops"`
	}
	if err := e.BindBody(&body); err != nil {
		return apis.NewBadRequestError(msgBadRequest, err)
	}
	results, err := Sync(e.App, e.Request.PathValue("householdId"), e.Auth.Id, body.Ops)
	if err != nil {
		return err
	}
	return e.JSON(http.StatusOK, map[string]any{"results": results})
}

func handleClearChecked(e *core.RequestEvent) error {
	n, err := ClearChecked(e.App, e.Request.PathValue("householdId"), e.Request.PathValue("listId"), e.Auth.Id)
	if err != nil {
		return err
	}
	return e.JSON(http.StatusOK, map[string]any{"deleted": n})
}

func handleSuggestions(e *core.RequestEvent) error {
	rows, err := Suggestions(e.App, e.Request.PathValue("householdId"), e.Request.URL.Query().Get("q"))
	if err != nil {
		return err
	}
	return e.JSON(http.StatusOK, map[string]any{"items": rows})
}

func handleDeleteSuggestion(e *core.RequestEvent) error {
	if err := DeleteSuggestion(e.App, e.Request.PathValue("householdId"), e.Request.PathValue("suggestionId")); err != nil {
		return err
	}
	return e.NoContent(http.StatusNoContent)
}

func handleCategoryOrder(e *core.RequestEvent) error {
	var body struct {
		Order []string `json:"order"`
	}
	if err := e.BindBody(&body); err != nil {
		return apis.NewBadRequestError(msgBadRequest, err)
	}
	house := e.Request.PathValue("householdId")
	if err := SetCategoryOrder(e.App, house, body.Order); err != nil {
		return err
	}
	return e.JSON(http.StatusOK, map[string]any{"order": body.Order})
}
