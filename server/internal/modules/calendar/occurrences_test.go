package calendar_test

import (
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"

	"github.com/raultrujillo27/home-hub/server/internal/core/coretest"
	"github.com/raultrujillo27/home-hub/server/internal/modules/calendar"
)

func TestOccurrencesRange(t *testing.T) {
	w := calWorld(t, true, nil)
	a := newAPI(t, w)
	td := today(t)
	bad, size := "El periodo no es válido.", "El periodo debe ser de 1 a 62 días."
	for _, c := range []struct {
		query  string
		status int
		msg    string
	}{
		{"", 400, bad},
		{"?from=" + td.String(), 400, bad},
		{"?from=2026-13-01&to=2026-12-01", 400, bad},
		{"?from=" + td.String() + "&to=" + td.AddDays(-1).String(), 400, size},
		{"?from=" + td.String() + "&to=" + td.AddDays(62).String(), 400, size},
		{"?from=" + td.String() + "&to=" + td.AddDays(61).String(), 200, `"truncated":false`},
		{"?from=" + td.String() + "&to=" + td.String(), 200, `"from":"` + td.String() + `"`},
		{"?from=" + td.AddYears(5).AddDays(1).String() + "&to=" + td.AddYears(5).AddDays(2).String(), 400, bad},
		{"?from=" + td.AddYears(-5).AddDays(-1).String() + "&to=" + td.AddYears(-5).String(), 400, bad},
		{"?from=" + td.AddYears(5).String() + "&to=" + td.AddYears(5).String(), 200, `"items":[`},
	} {
		status, body := a.do(http.MethodGet, routeURL(coretest.HouseA, "/occurrences"+c.query), coretest.Alice, nil)
		if status != c.status || !strings.Contains(body, c.msg) {
			t.Errorf("%q: %d %s, want %d %q", c.query, status, body, c.status, c.msg)
		}
	}
}

func TestOccurrencesContent(t *testing.T) {
	b := base(t)
	w := calWorld(t, true, func(app core.App) error {
		// A trip of 3 days (all day) starting the day before the range.
		coretest.Save(t, app, "calendar_events", "evtripa00000000", map[string]any{
			"household": coretest.HouseA, "title": "Viaje", "all_day": true, "start": noon(t, b.AddDays(-1)), "end": noon(t, b.AddDays(1)),
			"repeat": "none", "color": "purple", "reminder": "1d",
		})
		return nil
	})
	a := newAPI(t, w)
	l := a.occurrences(b, b.AddDays(13))
	if l.From != b.String() || l.To != b.AddDays(13).String() || l.Today != today(t).String() || l.Timezone != "Europe/Madrid" || l.Truncated {
		t.Fatalf("header: %+v", l)
	}
	got := []string{}
	for _, it := range l.Items {
		got = append(got, it.Event+" "+it.Day)
	}
	want := []string{
		"evtripa00000000 " + b.AddDays(-1).String(),
		evWeeklyA + " " + b.String(),
		evOnceA + " " + b.AddDays(1).String(),
		evWeeklyA + " " + b.AddDays(7).String(),
	}
	if !slices.Equal(got, want) {
		t.Fatalf("items %q, want %q", got, want)
	}
	trip, piano, once := l.Items[0], l.Items[1], l.Items[2]
	if !trip.AllDay || !slices.Equal(trip.Days, []string{b.AddDays(-1).String(), b.String(), b.AddDays(1).String()}) || trip.Recurring || trip.Reminder != "1d" {
		t.Fatalf("trip: %+v", trip)
	}
	if piano.Start != at(t, b, 18, 0) || piano.End != at(t, b, 19, 0) || piano.Title != "Clase de piano" || !piano.Recurring ||
		!piano.HasNotes || piano.Color != "blue" || !slices.Equal(piano.Members, []string{coretest.Carol}) || piano.Exception != "" ||
		!slices.Equal(piano.Days, []string{b.String()}) {
		t.Fatalf("piano: %+v", piano)
	}
	if once.HasNotes || once.Recurring || once.Members == nil {
		t.Fatalf("once: %+v", once)
	}
	// Notes are not part of the occurrences.
	if status, body := a.do(http.MethodGet, routeURL(coretest.HouseA, "/occurrences?from="+b.String()+"&to="+b.String()), coretest.Alice, nil); status != 200 || strings.Contains(body, "partituras") {
		t.Fatalf("notes leaked: %d %s", status, body)
	}
}

// All-day first, then by start, title and id within a day.
func TestOccurrencesOrder(t *testing.T) {
	b := base(t)
	w := calWorld(t, true, func(app core.App) error {
		for id, f := range map[string]map[string]any{
			"evorder1a000000": {"title": "Zeta", "start": at(t, b, 8, 0), "end": at(t, b, 9, 0)},
			"evorder2a000000": {"title": "Alfa", "start": at(t, b, 8, 0), "end": at(t, b, 9, 0)},
			"evorder3a000000": {"title": "Zzz", "all_day": true, "start": noon(t, b), "end": noon(t, b)},
		} {
			data := map[string]any{"household": coretest.HouseA, "repeat": "none", "color": "blue", "reminder": "none"}
			for k, v := range f {
				data[k] = v
			}
			coretest.Save(t, app, "calendar_events", id, data)
		}
		return nil
	})
	a := newAPI(t, w)
	l := a.occurrences(b, b)
	got := []string{}
	for _, it := range l.Items {
		got = append(got, it.Title)
	}
	if want := []string{"Zzz", "Alfa", "Zeta", "Clase de piano"}; !slices.Equal(got, want) {
		t.Fatalf("order %q, want %q", got, want)
	}
}

// More than MaxOccurrences in the range: the first ones, truncated.
func TestOccurrencesTruncated(t *testing.T) {
	b := base(t)
	w := calWorld(t, true, func(app core.App) error {
		for i := range 30 {
			coretest.Save(t, app, "calendar_events", "", map[string]any{
				"household": coretest.HouseA, "title": "Diario", "all_day": true, "start": noon(t, b.AddDays(-i)), "end": noon(t, b.AddDays(-i)),
				"repeat": "daily", "color": "blue", "reminder": "none",
			})
		}
		return nil
	})
	a := newAPI(t, w)
	l := a.occurrences(b, b.AddDays(61))
	if !l.Truncated || len(l.Items) != calendar.MaxOccurrences {
		t.Fatalf("truncated %v with %d items", l.Truncated, len(l.Items))
	}
	if first := l.Items[0]; first.Days[0] != b.String() {
		t.Fatalf("first item %+v", first)
	}
}

// "Solo este": edit, move and delete one occurrence of a series.
func TestOnlyThisOccurrence(t *testing.T) {
	w := calWorld(t, true, nil)
	a := newAPI(t, w)
	b := base(t)
	second, third := b.AddDays(7), b.AddDays(14)

	// Edit the title of the second one.
	status, body := a.do(http.MethodPut, occURL(coretest.HouseA, evWeeklyA, second), coretest.Carol, map[string]any{"title": "Piano: examen", "household": coretest.HouseB, "kind": "cancelled"})
	if status != 200 || !strings.Contains(body, `"exception":{`) || !strings.Contains(body, `"kind":"modified"`) {
		t.Fatalf("edit second: %d %s", status, body)
	}
	ex, err := a.app.FindFirstRecordByFilter("calendar_exceptions", "event = {:e} && occurrence_day = {:d}", dbx.Params{"e": evWeeklyA, "d": second.String()})
	if err != nil {
		t.Fatal(err)
	}
	if ex.GetString("household") != coretest.HouseA || ex.GetString("updated_by") != coretest.Carol || ex.GetString("notes") != "Llevar partituras" ||
		!slices.Equal(ex.GetStringSlice("members"), []string{coretest.Carol}) || ex.GetString("start") != at(t, second, 18, 0) {
		t.Fatalf("exception: %v", ex.PublicExport())
	}
	l := a.occurrences(b, third)
	if it := l.find(evWeeklyA, second); it == nil || it.Title != "Piano: examen" || it.Exception != ex.Id || !it.Recurring {
		t.Fatalf("edited occurrence: %+v", it)
	}
	if it := l.find(evWeeklyA, third); it == nil || it.Title != "Clase de piano" {
		t.Fatalf("third: %+v", it)
	}

	// Move the second one to the day after the range start, 9:00, as all-day: then timed again.
	status, body = a.do(http.MethodPut, occURL(coretest.HouseA, evWeeklyA, second), coretest.Alice, map[string]any{
		"start": at(t, third.AddDays(1), 9, 0), "end": at(t, third.AddDays(1), 10, 0),
	})
	if status != 200 {
		t.Fatalf("move: %d %s", status, body)
	}
	l = a.occurrences(third, third.AddDays(1))
	if it := l.find(evWeeklyA, second); it == nil || it.Start != at(t, third.AddDays(1), 9, 0) || it.Title != "Piano: examen" ||
		!slices.Equal(it.Days, []string{third.AddDays(1).String()}) {
		t.Fatalf("moved occurrence (original day outside the range): %+v", l.Items)
	}
	if l := a.occurrences(second, second); l.find(evWeeklyA, second) != nil {
		t.Fatalf("moved occurrence still on its day: %+v", l.Items)
	}

	// Delete the third one, and then the (modified) second one.
	if status, body := a.do(http.MethodDelete, occURL(coretest.HouseA, evWeeklyA, third), coretest.Alice, nil); status != 204 {
		t.Fatalf("delete third: %d %s", status, body)
	}
	if status, body := a.do(http.MethodDelete, occURL(coretest.HouseA, evWeeklyA, second), coretest.Alice, nil); status != 204 {
		t.Fatalf("delete second: %d %s", status, body)
	}
	// Twice is fine.
	if status, body := a.do(http.MethodDelete, occURL(coretest.HouseA, evWeeklyA, second), coretest.Alice, nil); status != 204 {
		t.Fatalf("delete second again: %d %s", status, body)
	}
	l = a.occurrences(b, third.AddDays(7))
	if l.find(evWeeklyA, second) != nil || l.find(evWeeklyA, third) != nil || l.find(evWeeklyA, b) == nil || l.find(evWeeklyA, third.AddDays(7)) == nil {
		t.Fatalf("after deleting: %+v", l.Items)
	}
	ex = a.record("calendar_exceptions", ex.Id)
	if ex.GetString("kind") != "cancelled" || ex.GetString("title") != "" {
		t.Fatalf("cancelled exception keeps data: %v", ex.PublicExport())
	}
	if n := a.count("calendar_exceptions", nil); n != 2 {
		t.Fatalf("exceptions = %d", n)
	}
	// A deleted occurrence cannot be edited.
	if status, body := a.do(http.MethodPut, occURL(coretest.HouseA, evWeeklyA, third), coretest.Alice, map[string]any{"title": "X"}); status != 404 {
		t.Fatalf("edit deleted: %d %s", status, body)
	}
}

func TestOnlyThisErrors(t *testing.T) {
	w := calWorld(t, true, nil)
	a := newAPI(t, w)
	b := base(t)
	for _, c := range []struct {
		name, method, url string
		body              any
		status            int
		msg               string
	}{
		{"not an occurrence", http.MethodPut, occURL(coretest.HouseA, evWeeklyA, b.AddDays(1)), map[string]any{"title": "X"}, 400, "Ese día no es una aparición del evento."},
		{"before the start", http.MethodDelete, occURL(coretest.HouseA, evWeeklyA, b.AddDays(-7)), nil, 400, "Ese día no es una aparición del evento."},
		{"bad day", http.MethodDelete, routeURL(coretest.HouseA, "/events/"+evWeeklyA+"/occurrences/2027-02-30"), nil, 400, "El día no es válido."},
		{"not a series", http.MethodPut, occURL(coretest.HouseA, evOnceA, b.AddDays(1)), map[string]any{"title": "X"}, 400, "Este evento no se repite."},
		{"unknown event", http.MethodPut, occURL(coretest.HouseA, "evunknown000000", b), map[string]any{"title": "X"}, 404, "El evento no existe."},
		{"invalid title", http.MethodPut, occURL(coretest.HouseA, evWeeklyA, b), map[string]any{"title": ""}, 400, "El título es obligatorio."},
		{"member of B", http.MethodPut, occURL(coretest.HouseA, evWeeklyA, b), map[string]any{"members": []string{coretest.Bob}}, 400, "Cada persona debe ser miembro de la casa."},
		{"all-day reminder", http.MethodPut, occURL(coretest.HouseA, evWeeklyA, b), map[string]any{"all_day": true, "reminder": "1h"}, 400, "En un evento de todo el día solo se puede avisar el día antes."},
		{"too long", http.MethodPut, occURL(coretest.HouseA, evWeeklyA, b), map[string]any{"end": at(t, b.AddDays(40), 9, 0)}, 400, "Un evento no puede durar más de 31 días."},
	} {
		status, body := a.do(c.method, c.url, coretest.Alice, c.body)
		if status != c.status || !strings.Contains(body, c.msg) {
			t.Errorf("%s: %d %s, want %d %q", c.name, status, body, c.status, c.msg)
		}
	}
	if n := a.count("calendar_exceptions", nil); n != 0 {
		t.Fatalf("exceptions = %d", n)
	}
	// An all-day "solo este" keeps the day at 12:00 local.
	status, body := a.do(http.MethodPut, occURL(coretest.HouseA, evWeeklyA, b), coretest.Alice, map[string]any{"all_day": true, "start": b.String(), "end": b.AddDays(1).String()})
	if status != 200 || !strings.Contains(body, `"start":"`+noon(t, b)+`"`) || !strings.Contains(body, `"end":"`+noon(t, b.AddDays(1))+`"`) {
		t.Fatalf("all-day occurrence: %d %s", status, body)
	}
}

// "Todos" without a time change: saved in the series and copied to the
// modified exceptions (the changed fields); cancelled ones stay.
func TestAllOccurrencesWithoutTimeChange(t *testing.T) {
	w := calWorld(t, true, nil)
	a := newAPI(t, w)
	b := base(t)
	a.do(http.MethodPut, occURL(coretest.HouseA, evWeeklyA, b.AddDays(7)), coretest.Alice, map[string]any{"title": "Examen", "start": at(t, b.AddDays(8), 18, 0), "end": at(t, b.AddDays(8), 19, 0)})
	a.do(http.MethodDelete, occURL(coretest.HouseA, evWeeklyA, b.AddDays(14)), coretest.Alice, nil)

	status, body := a.do(http.MethodPatch, eventsURL+"/"+evWeeklyA, coretest.Carol, map[string]any{"color": "red", "location": "Conservatorio", "members": []string{coretest.Alice, coretest.Carol}})
	if status != 200 {
		t.Fatalf("update all: %d %s", status, body)
	}
	if n := a.count("calendar_exceptions", nil); n != 2 {
		t.Fatalf("exceptions = %d", n)
	}
	l := a.occurrences(b, b.AddDays(21))
	moved := l.find(evWeeklyA, b.AddDays(7))
	if moved == nil || moved.Title != "Examen" || moved.Color != "red" || moved.Location != "Conservatorio" ||
		!slices.Equal(moved.Members, []string{coretest.Alice, coretest.Carol}) || moved.Start != at(t, b.AddDays(8), 18, 0) {
		t.Fatalf("modified occurrence: %+v", moved)
	}
	if l.find(evWeeklyA, b.AddDays(14)) != nil {
		t.Fatal("cancelled occurrence is back")
	}
	if first := l.find(evWeeklyA, b); first == nil || first.Color != "red" {
		t.Fatalf("series: %+v", first)
	}
}

// "Todos" with a time change deletes every exception; deleting the series
// deletes them too.
func TestAllOccurrencesTimeChange(t *testing.T) {
	b := base(t)
	for _, change := range []map[string]any{
		{"start": at(t, b, 17, 0)},
		{"end": at(t, b, 20, 0)},
		{"repeat": "daily"},
		{"repeat_until": b.AddDays(30).String()},
		{"all_day": true},
	} {
		w := calWorld(t, true, nil)
		a := newAPI(t, w)
		a.do(http.MethodPut, occURL(coretest.HouseA, evWeeklyA, b.AddDays(7)), coretest.Alice, map[string]any{"title": "Examen"})
		a.do(http.MethodDelete, occURL(coretest.HouseA, evWeeklyA, b.AddDays(14)), coretest.Alice, nil)
		if n := a.count("calendar_exceptions", nil); n != 2 {
			t.Fatalf("exceptions = %d", n)
		}
		status, body := a.do(http.MethodPatch, eventsURL+"/"+evWeeklyA, coretest.Alice, change)
		if status != 200 {
			t.Fatalf("update %v: %d %s", change, status, body)
		}
		if n := a.count("calendar_exceptions", nil); n != 0 {
			t.Fatalf("%v: exceptions = %d", change, n)
		}
	}

	w := calWorld(t, true, nil)
	a := newAPI(t, w)
	a.do(http.MethodPut, occURL(coretest.HouseA, evWeeklyA, b.AddDays(7)), coretest.Alice, map[string]any{"title": "Examen"})
	// Sending the same times again is not a time change.
	if status, body := a.do(http.MethodPatch, eventsURL+"/"+evWeeklyA, coretest.Alice, map[string]any{"start": at(t, b, 18, 0), "end": at(t, b, 19, 0), "repeat": "weekly", "title": "Piano"}); status != 200 {
		t.Fatalf("same times: %d %s", status, body)
	}
	if n := a.count("calendar_exceptions", nil); n != 1 {
		t.Fatalf("exceptions after same times = %d", n)
	}
	if status, body := a.do(http.MethodDelete, eventsURL+"/"+evWeeklyA, coretest.Alice, nil); status != 204 {
		t.Fatalf("delete series: %d %s", status, body)
	}
	if n := a.count("calendar_exceptions", nil); n != 0 {
		t.Fatalf("exceptions after deleting = %d", n)
	}
}

// Upcoming (for E8): occurrences starting in [from, to) with their reminder
// and recipients (involved people still members, or the whole household).
func TestUpcoming(t *testing.T) {
	w := calWorld(t, true, nil)
	a := newAPI(t, w)
	b := base(t)
	from, err := time.Parse("2006-01-02 15:04:05.000Z", at(t, b, 0, 0))
	if err != nil {
		t.Fatal(err)
	}
	items, err := calendar.Upcoming(a.app, coretest.HouseA, from, from.Add(48*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 2 || items[0].Event != evWeeklyA || items[1].Event != evOnceA {
		t.Fatalf("items: %+v", items)
	}
	if !slices.Equal(items[0].Recipients, []string{coretest.Carol}) || items[1].Reminder != "1h" {
		t.Fatalf("piano: %+v / once: %+v", items[0], items[1])
	}
	all := items[1].Recipients
	slices.Sort(all)
	if !slices.Equal(all, []string{coretest.Alice, coretest.Carol}) {
		t.Fatalf("whole house: %v", all)
	}
	// Carol leaves: the piano goes to the whole house (Alice).
	m, err := a.app.FindRecordById("memberships", coretest.MembershipCarolA)
	if err != nil {
		t.Fatal(err)
	}
	if err := a.app.Delete(m); err != nil {
		t.Fatal(err)
	}
	items, err = calendar.Upcoming(a.app, coretest.HouseA, from, from.Add(24*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 || !slices.Equal(items[0].Recipients, []string{coretest.Alice}) {
		t.Fatalf("after Carol left: %+v", items)
	}
	if _, err := calendar.Upcoming(a.app, coretest.HouseA, from, from.Add(63*24*time.Hour)); err == nil {
		t.Fatal("range over 62 days accepted")
	}
}

// At most MaxExceptions exceptions per series.
func TestExceptionLimit(t *testing.T) {
	b := base(t)
	w := calWorld(t, true, func(app core.App) error {
		return app.RunInTransaction(func(tx core.App) error {
			c, err := tx.FindCollectionByNameOrId("calendar_exceptions")
			if err != nil {
				return err
			}
			for i := 1; i <= calendar.MaxExceptions; i++ {
				r := core.NewRecord(c)
				r.Load(map[string]any{"household": coretest.HouseA, "event": evWeeklyA, "occurrence_day": b.AddDays(7 * i).String(), "kind": "cancelled"})
				if err := tx.Save(r); err != nil {
					return err
				}
			}
			return nil
		})
	})
	a := newAPI(t, w)
	msg := "Este evento ya tiene el máximo de 500 días cambiados o borrados."
	if status, out := a.do(http.MethodPut, occURL(coretest.HouseA, evWeeklyA, b), coretest.Alice, map[string]any{"title": "X"}); status != 400 || !strings.Contains(out, msg) {
		t.Fatalf("edit over the limit: %d %s", status, out)
	}
	if status, out := a.do(http.MethodDelete, occURL(coretest.HouseA, evWeeklyA, b), coretest.Alice, nil); status != 400 || !strings.Contains(out, msg) {
		t.Fatalf("delete over the limit: %d %s", status, out)
	}
	// An existing exception can still change.
	if status, out := a.do(http.MethodDelete, occURL(coretest.HouseA, evWeeklyA, b.AddDays(7)), coretest.Alice, nil); status != 204 {
		t.Fatalf("existing exception: %d %s", status, out)
	}
	if n := a.count("calendar_exceptions", nil); n != calendar.MaxExceptions {
		t.Fatalf("exceptions = %d", n)
	}
}
