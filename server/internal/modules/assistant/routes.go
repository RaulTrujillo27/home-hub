package assistant

import (
	"io"
	"net/http"

	"github.com/pocketbase/pocketbase/apis"
	"github.com/pocketbase/pocketbase/core"

	"github.com/raultrujillo27/home-hub/server/internal/modules"
)

// Request body limits: propose carries at most 500 characters; confirm at
// most 20 cards.
const (
	maxProposeBody = 8 << 10
	maxConfirmBody = 64 << 10
)

const msgBadRequest = "La petición no es válida."

// bindRoutes mounts /api/m/assistant/households/{householdId}/...; the group
// already answers 401/403 (session, membership, module enabled). Handlers
// are thin: the logic lives in Service. Request bodies are never logged.
func bindRoutes(se *core.ServeEvent, svc *Service) {
	g := modules.Routes(se, ID)
	g.GET("/status", func(e *core.RequestEvent) error {
		st, err := svc.Status(e.Request.Context(), e.App, e.Request.PathValue("householdId"))
		if err != nil {
			return err
		}
		return e.JSON(http.StatusOK, st)
	})
	g.POST("/propose", func(e *core.RequestEvent) error {
		var body struct {
			Text string `json:"text"`
		}
		if err := readJSON(e, maxProposeBody, msgLongText, &body); err != nil {
			return err
		}
		p, err := svc.Propose(e.Request.Context(), e.App, e.Request.PathValue("householdId"), e.Auth.Id, body.Text)
		if err != nil {
			return err
		}
		return e.JSON(http.StatusOK, p)
	})
	g.POST("/confirm", func(e *core.RequestEvent) error {
		var body struct {
			Items []Card `json:"items"`
		}
		if err := readJSON(e, maxConfirmBody, msgTooManyCards, &body); err != nil {
			return err
		}
		res, err := svc.Confirm(e.App, e.Request.PathValue("householdId"), e.Auth.Id, body.Items)
		if err != nil {
			return err
		}
		return e.JSON(http.StatusOK, res)
	})
}

// readJSON decodes the body strictly (unknown fields are a 400). The
// decoding error is not returned: it could quote the body.
func readJSON(e *core.RequestEvent, limit int64, tooLarge string, v any) error {
	raw, err := io.ReadAll(io.LimitReader(e.Request.Body, limit+1))
	if err != nil {
		return err
	}
	if int64(len(raw)) > limit {
		return apis.NewBadRequestError(tooLarge, nil)
	}
	if err := strictDecode(raw, v); err != nil {
		return apis.NewBadRequestError(msgBadRequest, nil)
	}
	return nil
}
