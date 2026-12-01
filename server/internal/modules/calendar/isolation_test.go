package calendar_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"

	"github.com/raultrujillo27/home-hub/server/internal/core/coretest"
)

const fixtureEvent = "evfixture000000"

func enableAll(t testing.TB, app core.App) {
	enable(t, app, map[string]bool{coretest.HouseA: true, coretest.HouseB: true, coretest.HouseC: true})
}

func TestCalendarEventsIsolation(t *testing.T) {
	b := base(t)
	coretest.AssertIsolation(t, coretest.Case{
		Collection: "calendar_events",
		Fields: map[string]any{
			"title": "Médico", "all_day": false, "start": at(t, b, 9, 0), "end": at(t, b, 10, 0),
			"repeat": "weekly", "color": "blue", "reminder": "none",
		},
		Setup: func(app core.App) error {
			enableAll(t, app)
			return nil
		},
		Register: register,
	})
}

// Exceptions are read-only through the records API, for everyone.
func TestCalendarExceptionsIsolation(t *testing.T) {
	b := base(t)
	coretest.AssertIsolation(t, coretest.Case{
		Collection: "calendar_exceptions",
		Fields: map[string]any{
			"event": fixtureEvent, "occurrence_day": b.AddDays(7).String(), "kind": "cancelled",
		},
		Setup: func(app core.App) error {
			enableAll(t, app)
			coretest.Save(t, app, "calendar_events", fixtureEvent, map[string]any{
				"household": coretest.HouseA, "title": "Médico", "start": at(t, b, 9, 0), "end": at(t, b, 10, 0),
				"repeat": "weekly", "color": "blue", "reminder": "none",
			})
			return nil
		},
		Register: register,
		ReadOnly: true,
	})
}

// Module disabled in A: nothing is readable or writable (records API and
// /api/m), and the data is back intact after re-enabling.
func TestCalendarDisabledBlocksEverything(t *testing.T) {
	b := base(t)
	w := calWorld(t, false, func(app core.App) error {
		coretest.Save(t, app, "calendar_exceptions", "exa000000000000", map[string]any{
			"household": coretest.HouseA, "event": evWeeklyA, "occurrence_day": b.AddDays(7).String(), "kind": "cancelled",
		})
		return nil
	})
	a := newAPI(t, w)
	alice := coretest.Alice

	for _, url := range []string{eventsURL, exceptionsURL} {
		if status, body := a.do(http.MethodGet, url, alice, nil); status != 200 || !strings.Contains(body, `"totalItems":0`) {
			t.Fatalf("list %s while disabled: %d %s", url, status, body)
		}
	}
	if status, _ := a.do(http.MethodGet, eventsURL+"/"+evWeeklyA, alice, nil); status != 404 {
		t.Fatalf("view event while disabled: %d", status)
	}
	if status, _ := a.do(http.MethodGet, exceptionsURL+"/exa000000000000", alice, nil); status != 404 {
		t.Fatalf("view exception while disabled: %d", status)
	}
	if status, _ := a.do(http.MethodPost, eventsURL, alice, newEvent(t, nil)); status != 400 {
		t.Fatalf("create while disabled: %d", status)
	}
	if status, _ := a.do(http.MethodPatch, eventsURL+"/"+evWeeklyA, alice, map[string]any{"title": "X"}); status != 404 {
		t.Fatalf("update while disabled: %d", status)
	}
	if status, _ := a.do(http.MethodDelete, eventsURL+"/"+evWeeklyA, alice, nil); status != 404 {
		t.Fatalf("delete while disabled: %d", status)
	}
	notEnabled := "Este módulo no está activado en esta casa"
	for _, r := range []struct {
		method, url string
		body        any
	}{
		{http.MethodGet, routeURL(coretest.HouseA, "/occurrences?from="+b.String()+"&to="+b.AddDays(6).String()), nil},
		{http.MethodPut, occURL(coretest.HouseA, evWeeklyA, b), map[string]any{"title": "X"}},
		{http.MethodDelete, occURL(coretest.HouseA, evWeeklyA, b), nil},
	} {
		status, body := a.do(r.method, r.url, alice, r.body)
		if status != 403 || !strings.Contains(body, notEnabled) {
			t.Fatalf("%s %s while disabled: %d %s", r.method, r.url, status, body)
		}
	}
	if a.count("calendar_events", dbx.HashExp{"household": coretest.HouseA}) != 2 || a.count("calendar_exceptions", nil) != 1 {
		t.Fatal("data changed while disabled")
	}
	if r := a.record("calendar_events", evWeeklyA); r.GetString("title") != "Clase de piano" {
		t.Fatal("event changed while disabled")
	}

	if status, body := a.do(http.MethodPut, "/api/hub/households/"+coretest.HouseA+"/modules/calendar", alice, map[string]any{"enabled": true}); status != 200 {
		t.Fatalf("re-enable: %d %s", status, body)
	}
	if status, body := a.do(http.MethodGet, eventsURL+"/"+evWeeklyA, alice, nil); status != 200 || !strings.Contains(body, "Clase de piano") {
		t.Fatalf("event after re-enable: %d %s", status, body)
	}
	if status, body := a.do(http.MethodGet, exceptionsURL, alice, nil); status != 200 || !strings.Contains(body, `"totalItems":1`) {
		t.Fatalf("exceptions after re-enable: %d %s", status, body)
	}
	if l := a.occurrences(b, b.AddDays(13)); l.find(evWeeklyA, b) == nil || l.find(evWeeklyA, b.AddDays(7)) != nil {
		t.Fatalf("occurrences after re-enable: %+v", l.Items)
	}
}

func TestCalendarRoutesAuth(t *testing.T) {
	b := base(t)
	w := calWorld(t, true, nil)
	a := newAPI(t, w)
	noAccess := "No tienes acceso a esta casa"
	routes := []struct {
		method, rest string
		body         any
	}{
		{http.MethodGet, "/occurrences?from=" + b.String() + "&to=" + b.AddDays(6).String(), nil},
		{http.MethodPut, "/events/" + evB + "/occurrences/" + b.String(), map[string]any{"title": "Mío"}},
		{http.MethodDelete, "/events/" + evB + "/occurrences/" + b.String(), nil},
	}
	for _, r := range routes {
		if status, _ := a.do(r.method, routeURL(coretest.HouseB, r.rest), "", r.body); status != 401 {
			t.Fatalf("anonymous %s %s: %d", r.method, r.rest, status)
		}
		for _, user := range []string{coretest.Alice, coretest.Carol, coretest.Admin} {
			status, body := a.do(r.method, routeURL(coretest.HouseB, r.rest), user, r.body)
			if status != 403 || !strings.Contains(body, noAccess) || strings.Contains(body, "Secreto") {
				t.Fatalf("%s on B %s %s: %d %s", user, r.method, r.rest, status, body)
			}
		}
		// An event of another house through one's own house: 404.
		if r.method != http.MethodGet {
			status, body := a.do(r.method, routeURL(coretest.HouseA, r.rest), coretest.Alice, r.body)
			if status != 404 || !strings.Contains(body, "El evento no existe.") || strings.Contains(body, "Secreto") {
				t.Fatalf("B's event via A %s: %d %s", r.method, status, body)
			}
		}
	}
	if a.count("calendar_exceptions", nil) != 0 {
		t.Fatal("exceptions changed")
	}
	if r := a.record("calendar_events", evB); r.GetString("title") != "Secreto de B" {
		t.Fatal("B's event changed")
	}
}

// The occurrences only include the household of the route.
func TestOccurrencesOnlyOwnHouse(t *testing.T) {
	b := base(t)
	w := calWorld(t, true, nil)
	a := newAPI(t, w)
	q := "/occurrences?from=" + b.String() + "&to=" + b.AddDays(6).String()
	status, body := a.do(http.MethodGet, routeURL(coretest.HouseA, q), coretest.Carol, nil)
	if status != 200 || !strings.Contains(body, evWeeklyA) || strings.Contains(body, evB) || strings.Contains(body, "Secreto de B") || strings.Contains(body, coretest.Bob) {
		t.Fatalf("occurrences A: %d %s", status, body)
	}
	status, body = a.do(http.MethodGet, routeURL(coretest.HouseB, q), coretest.Bob, nil)
	if status != 200 || !strings.Contains(body, evB) || strings.Contains(body, evWeeklyA) || strings.Contains(body, "Clase de piano") {
		t.Fatalf("occurrences B: %d %s", status, body)
	}
}

// Trap user (member of A and C): an event of C through A's routes is 404 and
// nothing is written.
func TestCalendarRoutesTrapUser(t *testing.T) {
	b := base(t)
	const evC = "evc000000000000"
	w := calWorld(t, true, func(app core.App) error {
		enable(t, app, map[string]bool{coretest.HouseC: true})
		coretest.Save(t, app, "calendar_events", evC, map[string]any{
			"household": coretest.HouseC, "title": "Secreto de C", "start": at(t, b, 9, 0), "end": at(t, b, 10, 0),
			"repeat": "daily", "color": "blue", "reminder": "none", "created_by": coretest.Carol,
		})
		return nil
	})
	a := newAPI(t, w)
	for _, method := range []string{http.MethodPut, http.MethodDelete} {
		var body any
		if method == http.MethodPut {
			body = map[string]any{"title": "Cambiado"}
		}
		status, out := a.do(method, occURL(coretest.HouseA, evC, b), coretest.Carol, body)
		if status != 404 || !strings.Contains(out, "El evento no existe.") || strings.Contains(out, "Secreto") {
			t.Fatalf("%s C's event via A: %d %s", method, status, out)
		}
	}
	if n := a.count("calendar_exceptions", nil); n != 0 {
		t.Fatalf("exceptions = %d", n)
	}
}
