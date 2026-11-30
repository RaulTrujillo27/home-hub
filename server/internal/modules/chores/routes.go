package chores

import (
	"net/http"
	"time"

	"github.com/pocketbase/pocketbase/core"

	"github.com/raultrujillo27/home-hub/server/internal/modules"
)

// bindRoutes mounts /api/m/chores/households/{householdId}/...; the group
// already answers 401/403 (session, membership, module enabled). Handlers are
// thin: the logic lives in service.go.
func bindRoutes(se *core.ServeEvent) error {
	g := modules.Routes(se, ID)
	g.GET("/agenda", handleAgenda)
	g.POST("/tasks/{taskId}/done", handleMark(KindDone))
	g.POST("/tasks/{taskId}/skip", handleMark(KindSkipped))
	g.POST("/tasks/{taskId}/postpone", handlePostpone)
	g.POST("/tasks/{taskId}/undo", handleUndo)
	return se.Next()
}

func handleAgenda(e *core.RequestEvent) error {
	q := e.Request.URL.Query()
	a, err := BuildAgenda(e.App, e.Request.PathValue("householdId"), q.Get("from"), q.Get("to"), time.Now())
	if err != nil {
		return err
	}
	return e.JSON(http.StatusOK, a)
}

// actionBody is the body of the task actions.
type actionBody struct {
	DueOn      string `json:"due_on"`
	To         string `json:"to"`
	Completion string `json:"completion"`
}

func readBody(e *core.RequestEvent) (actionBody, error) {
	var b actionBody
	if err := e.BindBody(&b); err != nil {
		return b, e.BadRequestError("La petición no es válida.", nil)
	}
	return b, nil
}

func handleMark(kind string) func(e *core.RequestEvent) error {
	return func(e *core.RequestEvent) error {
		b, err := readBody(e)
		if err != nil {
			return err
		}
		res, err := Mark(e.App, e.Request.PathValue("householdId"), e.Request.PathValue("taskId"), b.DueOn, kind, e.Auth.Id, time.Now())
		if err != nil {
			return err
		}
		return e.JSON(http.StatusOK, res)
	}
}

func handlePostpone(e *core.RequestEvent) error {
	b, err := readBody(e)
	if err != nil {
		return err
	}
	task, err := Postpone(e.App, e.Request.PathValue("householdId"), e.Request.PathValue("taskId"), b.DueOn, b.To, time.Now())
	if err != nil {
		return err
	}
	return e.JSON(http.StatusOK, map[string]any{"task": task})
}

func handleUndo(e *core.RequestEvent) error {
	b, err := readBody(e)
	if err != nil {
		return err
	}
	task, err := Undo(e.App, e.Request.PathValue("householdId"), e.Request.PathValue("taskId"), b.Completion)
	if err != nil {
		return err
	}
	return e.JSON(http.StatusOK, map[string]any{"task": task})
}
