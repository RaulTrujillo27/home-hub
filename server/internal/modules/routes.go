package modules

import (
	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tools/router"

	hubcore "github.com/raultrujillo27/home-hub/server/internal/core"
)

// Routes returns the router group where module id mounts its HTTP routes:
//
//	/api/m/<id>/households/{householdId}/...
//
// Every route in it requires a session (401), membership of that household
// (403, the same whether the household exists or not) and the module enabled
// there (403). It is the only way a module may expose routes. Call it from the
// module's OnServe hook; handlers read the household with
// e.Request.PathValue("householdId").
func Routes(se *core.ServeEvent, id string) *router.RouterGroup[*core.RequestEvent] {
	g := se.Router.Group("/api/m/" + id + "/households/{householdId}")
	g.BindFunc(func(e *core.RequestEvent) error {
		if err := hubcore.AuthorizeModule(e.App, e.Auth, e.Request.PathValue("householdId"), id); err != nil {
			return err
		}
		return e.Next()
	})
	return g
}
