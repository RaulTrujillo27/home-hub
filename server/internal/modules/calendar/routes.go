package calendar

import (
	"net/http"
	"time"

	"github.com/pocketbase/pocketbase/core"

	"github.com/raultrujillo27/home-hub/server/internal/modules"
)

// bindRoutes mounts /api/m/calendar/households/{householdId}/...; the group
// already answers 401/403 (session, membership, module enabled). Handlers are
// thin: the logic lives in service.go.
func bindRoutes(se *core.ServeEvent) error {
	g := modules.Routes(se, ID)
	g.GET("/occurrences", handleOccurrences)
	g.PUT("/events/{eventId}/occurrences/{day}", handleEditOccurrence)
	g.DELETE("/events/{eventId}/occurrences/{day}", handleCancelOccurrence)
	return se.Next()
}

func handleOccurrences(e *core.RequestEvent) error {
	q := e.Request.URL.Query()
	l, err := Occurrences(e.App, e.Request.PathValue("householdId"), q.Get("from"), q.Get("to"), time.Now())
	if err != nil {
		return err
	}
	return e.JSON(http.StatusOK, l)
}

func handleEditOccurrence(e *core.RequestEvent) error {
	body := map[string]any{}
	if err := e.BindBody(&body); err != nil {
		return e.BadRequestError("La petición no es válida.", nil)
	}
	ex, err := EditOccurrence(e.App, e.Request.PathValue("householdId"), e.Request.PathValue("eventId"),
		e.Request.PathValue("day"), body, e.Auth.Id, time.Now())
	if err != nil {
		return err
	}
	return e.JSON(http.StatusOK, map[string]any{"exception": ex})
}

func handleCancelOccurrence(e *core.RequestEvent) error {
	err := CancelOccurrence(e.App, e.Request.PathValue("householdId"), e.Request.PathValue("eventId"),
		e.Request.PathValue("day"), e.Auth.Id, time.Now())
	if err != nil {
		return err
	}
	return e.NoContent(http.StatusNoContent)
}
