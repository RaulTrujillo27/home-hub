package expenses

import (
	"net/http"

	"github.com/pocketbase/pocketbase/core"

	"github.com/raultrujillo27/home-hub/server/internal/modules"
)

// bindRoutes mounts /api/m/expenses/households/{householdId}/...; the group
// already answers 401/403 (session, membership, module enabled). Handlers are
// thin: the logic lives in report.go, export.go and categories.go.
func bindRoutes(se *core.ServeEvent) error {
	g := modules.Routes(se, ID)
	g.GET("/report", handleReport)
	g.GET("/export.csv", handleExport)
	g.DELETE("/categories/{categoryId}", handleDeleteCategory)
	return se.Next()
}

func handleReport(e *core.RequestEvent) error {
	house := e.Request.PathValue("householdId")
	// First use: the default category exists even if it went missing.
	if err := ensureDefaultCategories(e.App, house); err != nil {
		return err
	}
	q := e.Request.URL.Query()
	r, err := BuildReport(e.App, house, q.Get("month"), q.Get("year"))
	if err != nil {
		return err
	}
	return e.JSON(http.StatusOK, r)
}

func handleExport(e *core.RequestEvent) error {
	q := e.Request.URL.Query()
	name, data, err := Export(e.App, e.Request.PathValue("householdId"), q.Get("month"), q.Get("year"))
	if err != nil {
		return err
	}
	h := e.Response.Header()
	h.Set("Content-Disposition", `attachment; filename="`+name+`"`)
	h.Set("Cache-Control", "no-store")
	return e.Blob(http.StatusOK, "text/csv; charset=utf-8", data)
}

func handleDeleteCategory(e *core.RequestEvent) error {
	moved, err := DeleteCategory(e.App, e.Request.PathValue("householdId"), e.Request.PathValue("categoryId"),
		e.Request.URL.Query().Get("moveTo"), e.Auth.Id)
	if err != nil {
		return err
	}
	return e.JSON(http.StatusOK, map[string]any{"moved": moved})
}
