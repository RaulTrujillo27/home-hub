package meals

import (
	"net/http"
	"time"

	"github.com/pocketbase/pocketbase/core"

	"github.com/raultrujillo27/home-hub/server/internal/modules"
	"github.com/raultrujillo27/home-hub/server/internal/modules/shopping"
)

// shoppingService is the only access of this module to shopping.
var shoppingService = shopping.NewService()

// bindRoutes mounts /api/m/meals/households/{householdId}/...; the group
// already answers 401/403 (session, membership, module enabled). Handlers are
// thin: the logic lives in service.go.
func bindRoutes(se *core.ServeEvent) error {
	g := modules.Routes(se, ID)
	g.GET("/tags", handleTags)
	g.POST("/menu/copy-week", handleCopyWeek)
	g.GET("/shopping-preview", handlePreview)
	g.POST("/send-to-shopping", handleSend)
	return se.Next()
}

func handleTags(e *core.RequestEvent) error {
	tags, err := Tags(e.App, e.Request.PathValue("householdId"))
	if err != nil {
		return err
	}
	return e.JSON(http.StatusOK, map[string]any{"tags": tags})
}

func handleCopyWeek(e *core.RequestEvent) error {
	var body struct {
		Week string `json:"week"`
	}
	if err := e.BindBody(&body); err != nil {
		return e.BadRequestError("La semana no es válida.", nil)
	}
	res, err := CopyWeek(e.App, e.Request.PathValue("householdId"), e.Auth.Id, body.Week)
	if err != nil {
		return err
	}
	return e.JSON(http.StatusOK, res)
}

func handlePreview(e *core.RequestEvent) error {
	q := e.Request.URL.Query()
	p, err := PreviewShopping(e.App, shoppingService, e.Request.PathValue("householdId"), e.Auth.Id, q.Get("from"), q.Get("to"), q.Get("list"), time.Now())
	if err != nil {
		return err
	}
	return e.JSON(http.StatusOK, p)
}

func handleSend(e *core.RequestEvent) error {
	var body struct {
		List  string     `json:"list"`
		Items []SendItem `json:"items"`
	}
	if err := e.BindBody(&body); err != nil {
		return e.BadRequestError("La petición no es válida.", nil)
	}
	res, err := SendToShopping(e.App, shoppingService, e.Request.PathValue("householdId"), e.Auth.Id, body.List, body.Items)
	if err != nil {
		return err
	}
	return e.JSON(http.StatusOK, res)
}
