package assistant_test

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/apis"
	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tests"

	"github.com/raultrujillo27/home-hub/server/internal/core/coretest"
	"github.com/raultrujillo27/home-hub/server/internal/modules"
	"github.com/raultrujillo27/home-hub/server/internal/modules/assistant"
	"github.com/raultrujillo27/home-hub/server/internal/modules/calendar"
	"github.com/raultrujillo27/home-hub/server/internal/modules/chores"
	"github.com/raultrujillo27/home-hub/server/internal/modules/shopping"
)

// Fixture: Alice ("Ana") owns A, Carol ("Luis", nickname "Lucho" in A) is a
// member of A and owner of C, Bob owns B. A and B have the assistant and the
// three target modules; C has the assistant disabled. Lists: "Súper"
// (default) and "Farmacia" in A, "Lista de B" in B.
const (
	listSuperA = "listsupera00000"
	listFarmaA = "listfarmaa00000"
	listB      = "listb0000000000"
)

func base(house string) string { return "/api/m/assistant/households/" + house }

// fakeEngine is a deterministic llama.cpp server.
type fakeEngine struct {
	srv *httptest.Server

	mu       sync.Mutex
	content  string // returned message content
	raw      string // if set, returned as the whole body
	status   int    // completions status (0 = 200)
	health   int    // /health status (0 = 200)
	block    chan struct{}
	started  chan struct{}
	calls    int
	lastBody []byte
}

func newFakeEngine(t *testing.T) *fakeEngine {
	f := &fakeEngine{content: `{"items":[],"not_understood":[]}`}
	f.srv = httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fakeEngine) serve(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	health, status, content, raw, block, started := f.health, f.status, f.content, f.raw, f.block, f.started
	f.mu.Unlock()
	switch r.URL.Path {
	case "/health":
		if health != 0 {
			w.WriteHeader(health)
		}
		return
	case "/v1/chat/completions":
	default:
		http.NotFound(w, r)
		return
	}
	body, _ := io.ReadAll(r.Body)
	f.mu.Lock()
	f.calls++
	f.lastBody = body
	f.mu.Unlock()
	if started != nil {
		started <- struct{}{}
	}
	if block != nil {
		select {
		case <-block:
		case <-r.Context().Done():
			return
		}
	}
	if status != 0 {
		w.WriteHeader(status)
		return
	}
	if raw != "" {
		_, _ = io.WriteString(w, raw)
		return
	}
	out, _ := json.Marshal(map[string]any{"choices": []any{map[string]any{"message": map[string]any{"role": "assistant", "content": content}}}})
	_, _ = w.Write(out)
}

func (f *fakeEngine) set(fn func(f *fakeEngine)) {
	f.mu.Lock()
	defer f.mu.Unlock()
	fn(f)
}

func (f *fakeEngine) callCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls
}

// clock is an injectable clock.
type clock struct {
	mu  sync.Mutex
	now time.Time
}

func (c *clock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *clock) advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
}

// world seeds the fixture; opts configures the assistant of every app.
func world(t *testing.T, opts assistant.Options) *coretest.World {
	t.Helper()
	w := coretest.NewWorld(t, func(app core.App) error {
		for house, mods := range map[string]map[string]bool{
			coretest.HouseA: {assistant.ID: true, shopping.ID: true, calendar.ID: true, chores.ID: true},
			coretest.HouseB: {assistant.ID: true, shopping.ID: true, calendar.ID: true, chores.ID: true},
			coretest.HouseC: {assistant.ID: false},
		} {
			for id, on := range mods {
				coretest.Save(t, app, "household_modules", "", map[string]any{"household": house, "module_id": id, "enabled": on})
			}
		}
		for id, name := range map[string]string{coretest.Alice: "Ana", coretest.Carol: "Luis", coretest.Bob: "Bob"} {
			u, err := app.FindRecordById("users", id)
			if err != nil {
				return err
			}
			u.Set("name", name)
			if err := app.Save(u); err != nil {
				return err
			}
		}
		m, err := app.FindRecordById("memberships", coretest.MembershipCarolA)
		if err != nil {
			return err
		}
		m.Set("nickname", "Lucho")
		if err := app.Save(m); err != nil {
			return err
		}
		coretest.Save(t, app, "shopping_lists", listSuperA, map[string]any{"household": coretest.HouseA, "name": "Súper", "is_default": true, "position": 0})
		coretest.Save(t, app, "shopping_lists", listFarmaA, map[string]any{"household": coretest.HouseA, "name": "Farmacia", "position": 1})
		coretest.Save(t, app, "shopping_lists", listB, map[string]any{"household": coretest.HouseB, "name": "Lista de B", "is_default": true, "position": 0})
		return nil
	})
	w.Register = func(app core.App) error {
		o := opts
		return modules.RegisterAll(app, []modules.Module{
			assistant.Module{Options: &o}, shopping.Module{}, calendar.Module{}, chores.Module{},
		})
	}
	return w
}

// api is an HTTP client over one test app (state carries over).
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

// do sends a JSON request as user ("" = anonymous). Safe from goroutines.
func (a *api) do(method, url, user string, body any) (int, string) {
	var reader io.Reader
	if body != nil {
		if s, ok := body.(string); ok {
			reader = strings.NewReader(s)
		} else {
			b, err := json.Marshal(body)
			if err != nil {
				panic(err)
			}
			reader = strings.NewReader(string(b))
		}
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

func (a *api) propose(user, house, text string) (int, string) {
	return a.do(http.MethodPost, base(house)+"/propose", user, map[string]any{"text": text})
}

func (a *api) confirm(user, house string, items any) (int, string) {
	return a.do(http.MethodPost, base(house)+"/confirm", user, map[string]any{"items": items})
}

func (a *api) mustJSON(body string, out any) {
	a.t.Helper()
	if err := json.Unmarshal([]byte(body), out); err != nil {
		a.t.Fatalf("decode %s: %v", body, err)
	}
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

// created counts what the assistant may create anywhere.
func (a *api) created() [4]int {
	return [4]int{a.count("shopping_items", nil), a.count("calendar_events", nil), a.count("chores_tasks", nil), a.count("activity", nil)}
}

// madridToday is today in the fixture households' timezone.
func madridToday(t testing.TB) time.Time {
	loc, err := time.LoadLocation("Europe/Madrid")
	if err != nil {
		t.Fatal(err)
	}
	y, m, d := time.Now().In(loc).Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

// nextWeekday is the first wd strictly after today (D8).
func nextWeekday(today time.Time, wd time.Weekday) time.Time {
	n := (int(wd) - int(today.Weekday()) + 7) % 7
	if n == 0 {
		n = 7
	}
	return today.AddDate(0, 0, n)
}
