package expenses_test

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
	"github.com/raultrujillo27/home-hub/server/internal/modules/expenses"
)

// Fixture ids (15 lowercase alphanumeric characters, like PocketBase ids).
const (
	catSuperA = "catsupera000000"
	catOcioA  = "catocioa0000000"
	catOtrosA = "catotrosa000000"
	catSuperB = "catsuperb000000"
	catOtrosB = "catotrosb000000"

	entryA1 = "entrya100000000"
	entryA2 = "entrya200000000"
	entryA3 = "entrya300000000"
	entryB1 = "entryb100000000"

	categoriesURL = "/api/collections/expense_categories/records"
	entriesURL    = "/api/collections/expense_entries/records"
)

func register(app core.App) error {
	return modules.RegisterAll(app, []modules.Module{expenses.Module{}})
}

func routeURL(house, rest string) string { return "/api/m/expenses/households/" + house + rest }

// enable saves an expenses row of household_modules for each house.
func enable(t testing.TB, app core.App, states map[string]bool) {
	t.Helper()
	for house, on := range states {
		coretest.Save(t, app, "household_modules", "", map[string]any{"household": house, "module_id": expenses.ID, "enabled": on})
	}
}

// expensesWorld: expenses enabled in A (unless enabledInA is false) and B,
// not in C. Seeded without hooks:
//   - house A: Supermercado, Ocio and Otros (default); entries A1 (45,20 €,
//     Supermercado, paid by Alice, 2026-11-10), A2 (12,00 €, Ocio, paid by
//     Carol, 2026-11-20) and A3 (3,05 €, Supermercado, no payer, 2026-10-05);
//   - house B: Supermercado and Otros; entry B1 (999,99 €, 2026-11-15).
func expensesWorld(t *testing.T, enabledInA bool) *coretest.World {
	t.Helper()
	w := coretest.NewWorld(t, func(app core.App) error {
		enable(t, app, map[string]bool{coretest.HouseA: enabledInA, coretest.HouseB: true})
		cat := func(id, house, name, icon string, order int, isDefault bool) {
			coretest.Save(t, app, "expense_categories", id, map[string]any{"household": house, "name": name, "icon": icon, "order": order, "is_default": isDefault})
		}
		cat(catSuperA, coretest.HouseA, "Supermercado", "🛒", 0, false)
		cat(catOcioA, coretest.HouseA, "Ocio", "🎉", 1, false)
		cat(catOtrosA, coretest.HouseA, "Otros", "📦", 9, true)
		cat(catSuperB, coretest.HouseB, "Supermercado", "🛒", 0, false)
		cat(catOtrosB, coretest.HouseB, "Otros", "📦", 9, true)
		entry := func(id, house, category, paidBy, description, date string, amount int64) {
			coretest.Save(t, app, "expense_entries", id, map[string]any{
				"household": house, "category": category, "paid_by": paidBy, "description": description,
				"date": date, "amount": amount, "created_by": coretest.Alice, "updated_by": coretest.Alice,
			})
		}
		entry(entryA1, coretest.HouseA, catSuperA, coretest.Alice, "Mercadona", "2026-11-10 11:00:00.000Z", 4520)
		entry(entryA2, coretest.HouseA, catOcioA, coretest.Carol, "Cine", "2026-11-20 11:00:00.000Z", 1200)
		entry(entryA3, coretest.HouseA, catSuperA, "", "Pan", "2026-10-05 10:00:00.000Z", 305)
		entry(entryB1, coretest.HouseB, catSuperB, coretest.Bob, "Secreto de B", "2026-11-15 11:00:00.000Z", 99999)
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
	status, _, out := a.doRaw(method, url, user, body)
	return status, out
}

func (a *api) doRaw(method, url, user string, body any) (int, http.Header, string) {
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
	return rec.Code, rec.Header(), rec.Body.String()
}

// mustJSON decodes body into out or fails.
func (a *api) mustJSON(body string, out any) {
	a.t.Helper()
	if err := json.Unmarshal([]byte(body), out); err != nil {
		a.t.Fatalf("decode %s: %v", body, err)
	}
}

func (a *api) record(collection, id string) *core.Record {
	a.t.Helper()
	r, err := a.app.FindRecordById(collection, id)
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

// newEntry is a valid create body for house A, with overrides.
func newEntry(fields map[string]any) map[string]any {
	data := map[string]any{
		"household": coretest.HouseA, "category": catSuperA, "amount": 1250,
		"description": "Mercadona", "date": "2026-11-25 11:00:00.000Z",
	}
	for k, v := range fields {
		data[k] = v
	}
	return data
}
