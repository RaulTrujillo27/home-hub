package meals_test

import (
	"bytes"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/apis"
	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tests"

	"github.com/raultrujillo27/home-hub/server/internal/core/coretest"
	"github.com/raultrujillo27/home-hub/server/internal/modules"
	"github.com/raultrujillo27/home-hub/server/internal/modules/meals"
	"github.com/raultrujillo27/home-hub/server/internal/modules/shopping"
)

// Fixture ids (15 lowercase alphanumeric characters, like PocketBase ids).
const (
	recipeLentejasA = "reclentejasa000" // A: 4 servings
	recipeCocidoA   = "reccocidoa00000" // A: 2 servings
	recipeB         = "recb00000000000" // B: "Secreto de B"

	listSuperA = "listsupera00000"
	listFarmA  = "listfarma000000"
	listSuperB = "listsuperb00000"
	itemOnionA = "itemoniona00000" // pending "Cebolla" in Súper A

	recipesURL = "/api/collections/meals_recipes/records"
	entriesURL = "/api/collections/meals_menu_entries/records"
)

func register(app core.App) error {
	return modules.RegisterAll(app, []modules.Module{meals.Module{}, shopping.Module{}})
}

func routeURL(house, rest string) string { return "/api/m/meals/households/" + house + rest }

func madrid(t testing.TB) *time.Location { return loadLoc(t, "Europe/Madrid") }

func day(t testing.TB, s string) meals.Day {
	t.Helper()
	d, ok := meals.ParseDay(s)
	if !ok {
		t.Fatalf("bad day %q", s)
	}
	return d
}

// stored is how a day is saved in day (12:00 Madrid, in UTC).
func stored(t testing.TB, s string) string {
	return day(t, s).Stored(madrid(t)).Format("2006-01-02 15:04:05.000Z")
}

// enable saves meals and shopping rows of household_modules for each house.
func enable(t testing.TB, app core.App, states map[string]bool) {
	t.Helper()
	for house, on := range states {
		coretest.Save(t, app, "household_modules", "", map[string]any{"household": house, "module_id": meals.ID, "enabled": on})
		coretest.Save(t, app, "household_modules", "", map[string]any{"household": house, "module_id": shopping.ID, "enabled": true})
	}
}

func ingredients(lines ...string) []meals.Ingredient {
	out := make([]meals.Ingredient, len(lines))
	for i, l := range lines {
		out[i] = meals.ParseIngredient(l)
	}
	return out
}

// mealsWorld: meals (and shopping) enabled in A (meals off if enabledInA is
// false) and B, nothing in C. Seeded without hooks:
//   - A: "Lentejas" (4 servings) and "Cocido" (2), lists Súper (default, with
//     a pending "Cebolla") and Farmacia;
//   - B: "Secreto de B" and its Súper.
func mealsWorld(t *testing.T, enabledInA bool) *coretest.World {
	t.Helper()
	w := coretest.NewWorld(t, func(app core.App) error {
		enable(t, app, map[string]bool{coretest.HouseA: enabledInA, coretest.HouseB: true})
		recipe := func(id, house, title string, servings int, tags []string, lines ...string) {
			coretest.Save(t, app, "meals_recipes", id, map[string]any{
				"household": house, "title": title, "servings": servings, "ingredients": ingredients(lines...),
				"steps": []string{"Cocinar."}, "tags": tags, "created_by": coretest.Alice, "updated_by": coretest.Alice,
			})
		}
		recipe(recipeLentejasA, coretest.HouseA, "Lentejas", 4, []string{"cuchara", "invierno"},
			"300 g de lentejas", "1 cebolla", "2 zanahorias", "sal al gusto")
		recipe(recipeCocidoA, coretest.HouseA, "Cocido", 2, []string{"cuchara"},
			"200 g de garbanzos", "1/2 cebolla", "sal")
		recipe(recipeB, coretest.HouseB, "Secreto de B", 4, []string{"secreta"}, "1 kg de secreto")

		coretest.Save(t, app, "shopping_lists", listSuperA, map[string]any{"household": coretest.HouseA, "name": "Súper", "is_default": true, "position": 0})
		coretest.Save(t, app, "shopping_lists", listFarmA, map[string]any{"household": coretest.HouseA, "name": "Farmacia", "position": 1})
		coretest.Save(t, app, "shopping_lists", listSuperB, map[string]any{"household": coretest.HouseB, "name": "Súper", "is_default": true, "position": 0})
		coretest.Save(t, app, "shopping_items", itemOnionA, map[string]any{
			"household": coretest.HouseA, "list": listSuperA, "name": "Cebolla", "added_by": coretest.Alice,
			"source": "manual", "rev": 1, "versions": map[string]int{},
		})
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
		reader = bytes.NewReader(b)
	}
	req := httptest.NewRequest(method, url, reader)
	req.Header.Set("content-type", "application/json")
	return a.send(req, user)
}

func (a *api) send(req *http.Request, user string) (int, string) {
	if user != "" {
		req.Header.Set("Authorization", a.w.Auth(user)["Authorization"])
	}
	rec := httptest.NewRecorder()
	a.mux.ServeHTTP(rec, req)
	return rec.Code, rec.Body.String()
}

// multipart sends fields (JSON-encoded unless strings) and one photo.
func (a *api) multipart(method, url, user string, fields map[string]any, filename string, photo []byte) (int, string) {
	a.t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	for k, v := range fields {
		s, ok := v.(string)
		if !ok {
			b, err := json.Marshal(v)
			if err != nil {
				a.t.Fatal(err)
			}
			s = string(b)
		}
		if err := mw.WriteField(k, s); err != nil {
			a.t.Fatal(err)
		}
	}
	if photo != nil {
		fw, err := mw.CreateFormFile("photo", filename)
		if err != nil {
			a.t.Fatal(err)
		}
		if _, err := fw.Write(photo); err != nil {
			a.t.Fatal(err)
		}
	}
	if err := mw.Close(); err != nil {
		a.t.Fatal(err)
	}
	req := httptest.NewRequest(method, url, &buf)
	req.Header.Set("content-type", mw.FormDataContentType())
	return a.send(req, user)
}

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

// entry saves a menu entry directly (no hooks).
func (a *api) entry(id, house, d, slot string, position int, recipe, text string, servings int) {
	a.t.Helper()
	coretest.Save(a.t, a.app, "meals_menu_entries", id, map[string]any{
		"household": house, "day": stored(a.t, d), "slot": slot, "position": position,
		"recipe": recipe, "text": text, "servings": servings, "created_by": coretest.Alice, "updated_by": coretest.Alice,
	})
}

// entryDay is the Madrid day of a saved entry.
func (a *api) entryDay(id string) string {
	a.t.Helper()
	r := a.record("meals_menu_entries", id)
	if r == nil {
		a.t.Fatalf("entry %s not found", id)
	}
	return meals.DayIn(r.GetDateTime("day").Time(), madrid(a.t)).String()
}

func contains(body string, parts ...string) bool {
	for _, p := range parts {
		if !strings.Contains(body, p) {
			return false
		}
	}
	return true
}
