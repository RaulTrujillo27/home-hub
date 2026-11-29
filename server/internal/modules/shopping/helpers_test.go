package shopping_test

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/apis"
	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tests"

	"github.com/raultrujillo27/home-hub/server/internal/core/coretest"
	"github.com/raultrujillo27/home-hub/server/internal/modules"
	"github.com/raultrujillo27/home-hub/server/internal/modules/shopping"
)

// Fixture ids (15 lowercase alphanumeric characters, like PocketBase ids).
const (
	listSuperA = "listsupera00000"
	listFarmA  = "listfarma000000"
	listSuperB = "listsuperb00000"

	itemMilkA  = "itemmilka000000"
	itemBreadA = "itembreada00000"
	itemPillsA = "itempillsa00000"
	itemB      = "itemb0000000000"

	listsURL       = "/api/collections/shopping_lists/records"
	itemsURL       = "/api/collections/shopping_items/records"
	suggestionsURL = "/api/collections/shopping_suggestions/records"
	orderURL       = "/api/collections/shopping_category_order/records"
	opsURL         = "/api/collections/shopping_sync_ops/records"
)

func register(app core.App) error {
	return modules.RegisterAll(app, []modules.Module{shopping.Module{}})
}

func routeURL(house, rest string) string { return "/api/m/shopping/households/" + house + rest }

// enable saves a shopping row of household_modules for each house.
func enable(t testing.TB, app core.App, states map[string]bool) {
	t.Helper()
	for house, on := range states {
		coretest.Save(t, app, "household_modules", "", map[string]any{"household": house, "module_id": shopping.ID, "enabled": on})
	}
}

// shoppingWorld: shopping enabled in A (unless enabledInA is false) and B,
// not in C. House A has "Súper" (default) and "Farmacia"; house B has its
// default list. Items: milk (checked) and bread in Súper A, pills (checked)
// in Farmacia A, one checked item in B. Seeded without hooks, so house B's
// default list exists here but house C has none.
func shoppingWorld(t *testing.T, enabledInA bool) *coretest.World {
	t.Helper()
	w := coretest.NewWorld(t, func(app core.App) error {
		enable(t, app, map[string]bool{coretest.HouseA: enabledInA, coretest.HouseB: true})
		coretest.Save(t, app, "shopping_lists", listSuperA, map[string]any{"household": coretest.HouseA, "name": "Súper", "is_default": true, "position": 0})
		coretest.Save(t, app, "shopping_lists", listFarmA, map[string]any{"household": coretest.HouseA, "name": "Farmacia", "position": 1})
		coretest.Save(t, app, "shopping_lists", listSuperB, map[string]any{"household": coretest.HouseB, "name": "Súper", "is_default": true, "position": 0})
		item := func(id, house, list, name string, checked bool) {
			coretest.Save(t, app, "shopping_items", id, map[string]any{
				"household": house, "list": list, "name": name, "added_by": coretest.Alice,
				"checked": checked, "source": "manual", "rev": 1, "versions": map[string]int{},
			})
		}
		item(itemMilkA, coretest.HouseA, listSuperA, "Leche", true)
		item(itemBreadA, coretest.HouseA, listSuperA, "Pan", false)
		item(itemPillsA, coretest.HouseA, listFarmA, "Ibuprofeno", true)
		item(itemB, coretest.HouseB, listSuperB, "Cosa de B", true)
		return nil
	})
	w.Register = register
	return w
}

// api is an HTTP client over one test app (state carries over between calls).
type api struct {
	t   *testing.T
	w   *coretest.World
	app *tests.TestApp
	mux http.Handler
}

func newAPI(t *testing.T, w *coretest.World) *api {
	t.Helper()
	app := w.App(t)
	t.Cleanup(app.Cleanup)
	r, err := apis.NewRouter(app)
	if err != nil {
		t.Fatal(err)
	}
	se := &core.ServeEvent{App: app, Router: r}
	var mux http.Handler
	if err := app.OnServe().Trigger(se, func(e *core.ServeEvent) error {
		m, err := e.Router.BuildMux()
		mux = m
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return &api{t: t, w: w, app: app, mux: mux}
}

// do sends a JSON request as user ("" = anonymous) and returns status and body.
func (a *api) do(method, url, user string, body any) (int, string) {
	a.t.Helper()
	var reader io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			a.t.Fatal(err)
		}
		reader = strings.NewReader(string(b))
	}
	req := httptest.NewRequest(method, url, reader)
	req.Header.Set("content-type", "application/json")
	if user != "" {
		req.Header.Set("Authorization", a.w.Auth(user)["Authorization"])
	}
	rec := httptest.NewRecorder()
	a.mux.ServeHTTP(rec, req)
	return rec.Code, rec.Body.String()
}

type opResult struct {
	OpID      string         `json:"opId"`
	Status    string         `json:"status"`
	Reason    string         `json:"reason"`
	Ignored   []string       `json:"ignored"`
	Deleted   bool           `json:"deleted"`
	DeletedBy string         `json:"deletedBy"`
	Record    map[string]any `json:"record"`
}

// sync posts a batch and expects 200.
func (a *api) sync(house, user string, ops ...map[string]any) []opResult {
	a.t.Helper()
	status, body := a.do(http.MethodPost, routeURL(house, "/sync"), user, map[string]any{"ops": ops})
	if status != http.StatusOK {
		a.t.Fatalf("sync status %d: %s", status, body)
	}
	var out struct {
		Results []opResult `json:"results"`
	}
	if err := json.Unmarshal([]byte(body), &out); err != nil {
		a.t.Fatalf("sync body %s: %v", body, err)
	}
	if len(out.Results) != len(ops) {
		a.t.Fatalf("results = %d, want %d: %s", len(out.Results), len(ops), body)
	}
	return out.Results
}

func (a *api) item(id string) *core.Record {
	a.t.Helper()
	r, err := a.app.FindRecordById("shopping_items", id)
	if err != nil {
		return nil
	}
	return r
}

func (a *api) count(collection string, where dbx.Expression) int {
	a.t.Helper()
	var n int64
	var err error
	if where == nil {
		n, err = a.app.CountRecords(collection)
	} else {
		n, err = a.app.CountRecords(collection, where)
	}
	if err != nil {
		a.t.Fatal(err)
	}
	return int(n)
}

func wantStatus(t *testing.T, label string, got opResult, want string) {
	t.Helper()
	if got.Status != want {
		t.Fatalf("%s: status %q (reason %q), want %q", label, got.Status, got.Reason, want)
	}
}

func createOp(opID, id string, fields map[string]any) map[string]any {
	return map[string]any{"opId": opID, "type": "create", "id": id, "fields": fields}
}

func updateOp(opID, id string, baseRev int, fields map[string]any) map[string]any {
	return map[string]any{"opId": opID, "type": "update", "id": id, "baseRev": baseRev, "fields": fields}
}

func deleteOp(opID, id string) map[string]any {
	return map[string]any{"opId": opID, "type": "delete", "id": id}
}
