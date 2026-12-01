package calendar_test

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
	"github.com/pocketbase/pocketbase/tools/types"

	"github.com/raultrujillo27/home-hub/server/internal/core/coretest"
	"github.com/raultrujillo27/home-hub/server/internal/modules"
	"github.com/raultrujillo27/home-hub/server/internal/modules/calendar"
)

// Fixture ids (15 lowercase alphanumeric characters, like PocketBase ids).
const (
	evWeeklyA = "evweeklya000000" // A: weekly 18:00–19:00 from base, Carol
	evOnceA   = "evoncea00000000" // A: single, base+1 10:00–11:00
	evB       = "evb000000000000" // B: daily all-day from base, "Secreto de B"

	eventsURL     = "/api/collections/calendar_events/records"
	exceptionsURL = "/api/collections/calendar_exceptions/records"
)

func register(app core.App) error {
	return modules.RegisterAll(app, []modules.Module{calendar.Module{}})
}

func routeURL(house, rest string) string { return "/api/m/calendar/households/" + house + rest }

func madrid(t testing.TB) *time.Location {
	t.Helper()
	loc, err := time.LoadLocation("Europe/Madrid")
	if err != nil {
		t.Fatal(err)
	}
	return loc
}

// today is the current day in the fixture households' timezone (Madrid).
func today(t testing.TB) calendar.Day { return calendar.DayIn(time.Now(), madrid(t)) }

// base is the first day of the fixture series: a week from today.
func base(t testing.TB) calendar.Day { return today(t).AddDays(7) }

// at is the stored form of local time h:m on day d in Madrid.
func at(t testing.TB, d calendar.Day, h, m int) string {
	y, mo, dd := d.Date()
	return time.Date(y, mo, dd, h, m, 0, 0, madrid(t)).UTC().Format(types.DefaultDateLayout)
}

// after is the stored instant s plus d.
func after(t testing.TB, s string, d time.Duration) string {
	t.Helper()
	v, err := time.Parse(types.DefaultDateLayout, s)
	if err != nil {
		t.Fatal(err)
	}
	return v.Add(d).Format(types.DefaultDateLayout)
}

// noon is how an all-day day is stored (12:00 Madrid, in UTC).
func noon(t testing.TB, d calendar.Day) string {
	return d.Stored(madrid(t)).Format(types.DefaultDateLayout)
}

// enable saves a calendar row of household_modules for each house.
func enable(t testing.TB, app core.App, states map[string]bool) {
	t.Helper()
	for house, on := range states {
		coretest.Save(t, app, "household_modules", "", map[string]any{"household": house, "module_id": calendar.ID, "enabled": on})
	}
}

// calWorld: calendar enabled in A (unless enabledInA is false) and B, not in
// C. Seeded without hooks: evWeeklyA and evOnceA in A, evB in B.
func calWorld(t *testing.T, enabledInA bool, extra func(app core.App) error) *coretest.World {
	t.Helper()
	b := base(t)
	w := coretest.NewWorld(t, func(app core.App) error {
		enable(t, app, map[string]bool{coretest.HouseA: enabledInA, coretest.HouseB: true})
		coretest.Save(t, app, "calendar_events", evWeeklyA, map[string]any{
			"household": coretest.HouseA, "title": "Clase de piano", "all_day": false,
			"start": at(t, b, 18, 0), "end": at(t, b, 19, 0), "repeat": "weekly",
			"members": []string{coretest.Carol}, "color": "blue", "reminder": "none", "notes": "Llevar partituras",
			"created_by": coretest.Alice, "updated_by": coretest.Alice,
		})
		coretest.Save(t, app, "calendar_events", evOnceA, map[string]any{
			"household": coretest.HouseA, "title": "Dentista", "all_day": false,
			"start": at(t, b.AddDays(1), 10, 0), "end": at(t, b.AddDays(1), 11, 0), "repeat": "none",
			"color": "green", "reminder": "1h", "created_by": coretest.Alice, "updated_by": coretest.Alice,
		})
		coretest.Save(t, app, "calendar_events", evB, map[string]any{
			"household": coretest.HouseB, "title": "Secreto de B", "all_day": true,
			"start": noon(t, b), "end": noon(t, b), "repeat": "daily", "members": []string{coretest.Bob},
			"color": "red", "reminder": "none", "created_by": coretest.Bob, "updated_by": coretest.Bob,
		})
		if extra != nil {
			return extra(app)
		}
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

// occ is the decoded form of an occurrence.
type occ struct {
	Event     string   `json:"event"`
	Day       string   `json:"day"`
	Start     string   `json:"start"`
	End       string   `json:"end"`
	AllDay    bool     `json:"all_day"`
	Title     string   `json:"title"`
	Color     string   `json:"color"`
	Members   []string `json:"members"`
	Location  string   `json:"location"`
	HasNotes  bool     `json:"has_notes"`
	Reminder  string   `json:"reminder"`
	Recurring bool     `json:"recurring"`
	Exception string   `json:"exception"`
	Days      []string `json:"days"`
}

type occList struct {
	From      string `json:"from"`
	To        string `json:"to"`
	Today     string `json:"today"`
	Timezone  string `json:"timezone"`
	Truncated bool   `json:"truncated"`
	Items     []occ  `json:"items"`
}

// occurrences fetches house A's occurrences in [from, to] as Alice.
func (a *api) occurrences(from, to calendar.Day) occList {
	a.t.Helper()
	status, body := a.do(http.MethodGet, routeURL(coretest.HouseA, "/occurrences?from="+from.String()+"&to="+to.String()), coretest.Alice, nil)
	if status != 200 {
		a.t.Fatalf("occurrences: %d %s", status, body)
	}
	var out occList
	a.mustJSON(body, &out)
	return out
}

// find returns the occurrence of event with key day, or nil.
func (l occList) find(event string, day calendar.Day) *occ {
	for i := range l.Items {
		if l.Items[i].Event == event && l.Items[i].Day == day.String() {
			return &l.Items[i]
		}
	}
	return nil
}

// newEvent is a valid create body for house A, with overrides.
func newEvent(t testing.TB, fields map[string]any) map[string]any {
	b := base(t)
	data := map[string]any{
		"household": coretest.HouseA, "title": "Cena con los abuelos", "all_day": false,
		"start": at(t, b, 21, 0), "end": at(t, b, 23, 0), "repeat": "none",
	}
	for k, v := range fields {
		data[k] = v
	}
	return data
}

func occURL(house, event string, d calendar.Day) string {
	return routeURL(house, "/events/"+event+"/occurrences/"+d.String())
}
