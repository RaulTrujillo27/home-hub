package chores_test

import (
	"encoding/json"
	"io"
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
	"github.com/raultrujillo27/home-hub/server/internal/modules/chores"
)

// Fixture ids (15 lowercase alphanumeric characters, like PocketBase ids).
const (
	taskRotA   = "taskrota0000000" // A: daily, turns Alice → Carol, Alice's turn
	taskFixA   = "taskfixa0000000" // A: daily, fixed to Carol
	taskPauseA = "taskpausea00000" // A: daily, anyone, paused
	taskB      = "taskb0000000000" // B: daily, fixed to Bob, "Secreto de B"

	tasksURL       = "/api/collections/chores_tasks/records"
	completionsURL = "/api/collections/chores_completions/records"
)

func register(app core.App) error {
	return modules.RegisterAll(app, []modules.Module{chores.Module{}})
}

func routeURL(house, rest string) string { return "/api/m/chores/households/" + house + rest }

func madrid(t testing.TB) *time.Location {
	t.Helper()
	loc, err := time.LoadLocation("Europe/Madrid")
	if err != nil {
		t.Fatal(err)
	}
	return loc
}

// today is the current day in the fixture households' timezone (Madrid).
func today(t testing.TB) chores.Day { return chores.DayIn(time.Now(), madrid(t)) }

// stored is how a day is saved in due_on (12:00 local, in UTC).
func stored(t testing.TB, d chores.Day) string {
	return d.Stored(madrid(t)).Format("2006-01-02 15:04:05.000Z")
}

// enable saves a chores row of household_modules for each house.
func enable(t testing.TB, app core.App, states map[string]bool) {
	t.Helper()
	for house, on := range states {
		coretest.Save(t, app, "household_modules", "", map[string]any{"household": house, "module_id": chores.ID, "enabled": on})
	}
}

// choresWorld: chores enabled in A (unless enabledInA is false) and B, not in
// C. Seeded without hooks, all due today: taskRotA, taskFixA and taskPauseA in
// A, taskB in B.
func choresWorld(t *testing.T, enabledInA bool) *coretest.World {
	t.Helper()
	due := stored(t, today(t))
	w := coretest.NewWorld(t, func(app core.App) error {
		enable(t, app, map[string]bool{coretest.HouseA: enabledInA, coretest.HouseB: true})
		task := func(id, house, title string, fields map[string]any) {
			data := map[string]any{
				"household": house, "title": title, "repeat": "every_days", "interval_days": 1,
				"due_on": due, "created_by": coretest.Alice, "updated_by": coretest.Alice,
			}
			for k, v := range fields {
				data[k] = v
			}
			coretest.Save(t, app, "chores_tasks", id, data)
		}
		task(taskRotA, coretest.HouseA, "Sacar la basura", map[string]any{
			"assign_mode": "rotation", "rotation": []string{coretest.Alice, coretest.Carol}, "turn": coretest.Alice,
		})
		task(taskFixA, coretest.HouseA, "Regar", map[string]any{"assign_mode": "fixed", "assignee": coretest.Carol})
		task(taskPauseA, coretest.HouseA, "Pausada", map[string]any{"assign_mode": "anyone", "paused": true})
		task(taskB, coretest.HouseB, "Secreto de B", map[string]any{
			"assign_mode": "fixed", "assignee": coretest.Bob, "created_by": coretest.Bob, "updated_by": coretest.Bob,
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

// do sends a JSON request as user ("" = anonymous) and returns status and
// body. Safe to call from several goroutines.
func (a *api) do(method, url, user string, body any) (int, string) {
	var reader io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			panic(err)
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

// task returns a task with its due day in Madrid.
func (a *api) task(id string) (*core.Record, chores.Day) {
	a.t.Helper()
	r := a.record("chores_tasks", id)
	if r == nil {
		a.t.Fatalf("task %s not found", id)
	}
	return r, chores.DayIn(r.GetDateTime("due_on").Time(), madrid(a.t))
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

// newTask is a valid create body for house A, with overrides.
func newTask(fields map[string]any) map[string]any {
	data := map[string]any{
		"household": coretest.HouseA, "title": "Limpiar el baño", "icon": "🛁",
		"repeat": "every_days", "interval_days": 7, "assign_mode": "anyone",
	}
	for k, v := range fields {
		data[k] = v
	}
	return data
}

// mark posts an action (done, skip, postpone) for the vez on day d.
func (a *api) mark(house, task, action, user string, d chores.Day, extra map[string]any) (int, string) {
	body := map[string]any{"due_on": d.String()}
	for k, v := range extra {
		body[k] = v
	}
	return a.do(http.MethodPost, routeURL(house, "/tasks/"+task+"/"+action), user, body)
}
