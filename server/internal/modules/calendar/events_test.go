package calendar_test

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"

	"github.com/raultrujillo27/home-hub/server/internal/core/coretest"
	"github.com/raultrujillo27/home-hub/server/internal/modules/calendar"
)

func TestEventValidation(t *testing.T) {
	w := calWorld(t, true, nil)
	a := newAPI(t, w)
	b := base(t)
	tooMany := []string{}
	for i := range 21 {
		tooMany = append(tooMany, fmt.Sprintf("user%011d", i))
	}
	cases := []struct {
		name   string
		fields map[string]any
		status int
		msg    string
	}{
		{"empty title", map[string]any{"title": "  "}, 400, "El título es obligatorio."},
		{"long title", map[string]any{"title": strings.Repeat("a", 101)}, 400, "El título no puede superar 100 caracteres."},
		{"control chars", map[string]any{"title": "a\u0007b"}, 400, "El título no puede contener caracteres de control."},
		{"title 100 trimmed", map[string]any{"title": "  " + strings.Repeat("á", 100) + " "}, 200, `"title":"` + strings.Repeat("á", 100) + `"`},
		{"no start", map[string]any{"start": ""}, 400, "Indica cuándo empieza el evento."},
		{"end before start", map[string]any{"end": at(t, b, 20, 0)}, 400, "El final no puede ser anterior al inicio."},
		{"timed 31 days ok", map[string]any{"end": after(t, at(t, b, 21, 0), 31*24*time.Hour)}, 200, `"id":"`},
		{"timed over 31 days", map[string]any{"end": after(t, at(t, b, 21, 0), 31*24*time.Hour+time.Minute)}, 400, "Un evento no puede durar más de 31 días."},
		{"all-day 31 days ok", map[string]any{"all_day": true, "start": b.String(), "end": b.AddDays(30).String()}, 200, `"id":"`},
		{"all-day 32 days", map[string]any{"all_day": true, "start": b.String(), "end": b.AddDays(31).String()}, 400, "Un evento no puede durar más de 31 días."},
		{"year 1899", map[string]any{"start": "1899-12-31 10:00:00.000Z", "end": "1899-12-31 11:00:00.000Z"}, 400, "La fecha debe estar entre los años 1900 y 2100."},
		{"year 2101", map[string]any{"all_day": true, "start": "2101-01-01", "end": "2101-01-01"}, 400, "La fecha debe estar entre los años 1900 y 2100."},
		{"no repeat", map[string]any{"repeat": ""}, 400, "Elige si el evento se repite."},
		{"bad repeat", map[string]any{"repeat": "hourly"}, 400, "La repetición no es válida."},
		{"until before start", map[string]any{"repeat": "daily", "repeat_until": b.AddDays(-1).String()}, 400, "La repetición no puede terminar antes del primer día."},
		{"until after 2100", map[string]any{"repeat": "daily", "repeat_until": "2101-01-01"}, 400, "La fecha debe estar entre los años 1900 y 2100."},
		{"bad color", map[string]any{"color": "fuchsia"}, 400, "El color no es válido."},
		{"bad reminder", map[string]any{"reminder": "2d"}, 400, "El recordatorio no es válido."},
		{"all-day reminder 10m", map[string]any{"all_day": true, "start": b.String(), "end": b.String(), "reminder": "10m"}, 400, "En un evento de todo el día solo se puede avisar el día antes."},
		{"all-day reminder 1h", map[string]any{"all_day": true, "start": b.String(), "end": b.String(), "reminder": "1h"}, 400, "En un evento de todo el día solo se puede avisar el día antes."},
		{"all-day reminder 1d", map[string]any{"all_day": true, "start": b.String(), "end": b.String(), "reminder": "1d"}, 200, `"reminder":"1d"`},
		{"timed reminder 10m", map[string]any{"reminder": "10m"}, 200, `"reminder":"10m"`},
		{"member of other house", map[string]any{"members": []string{coretest.Alice, coretest.Bob}}, 400, "Cada persona debe ser miembro de la casa."},
		{"admin without membership", map[string]any{"members": []string{coretest.Admin}}, 400, "Cada persona debe ser miembro de la casa."},
		{"too many members", map[string]any{"members": tooMany}, 400, "Como máximo 20 personas por evento."},
		{"long location", map[string]any{"location": strings.Repeat("l", 201)}, 400, "El lugar no puede superar 200 caracteres."},
		{"location control", map[string]any{"location": "a\nb"}, 400, "El lugar no puede contener caracteres de control."},
		{"long notes", map[string]any{"notes": strings.Repeat("n", 2001)}, 400, "Las notas no pueden superar 2000 caracteres."},
		{"notes control", map[string]any{"notes": "a\u0000b"}, 400, "Las notas no pueden contener caracteres de control."},
		{"notes with lines", map[string]any{"notes": "Primera\nSegunda\tcon tab", "location": "Calle Mayor 1"}, 200, `"notes":"Primera\nSegunda\tcon tab"`},
	}
	for i, c := range cases {
		// PocketBase limits record creation per IP: a fresh app every 15.
		if i > 0 && i%15 == 0 {
			a = newAPI(t, w)
		}
		status, out := a.do(http.MethodPost, eventsURL, coretest.Alice, newEvent(t, c.fields))
		if status != c.status || !strings.Contains(out, c.msg) {
			t.Errorf("%s: %d %s, want %d %q", c.name, status, out, c.status, c.msg)
		}
	}
	// Same checks on update.
	status, out := a.do(http.MethodPatch, eventsURL+"/"+evWeeklyA, coretest.Carol, map[string]any{"title": ""})
	if status != 400 || !strings.Contains(out, "El título es obligatorio.") {
		t.Fatalf("update empty title: %d %s", status, out)
	}
	status, out = a.do(http.MethodPatch, eventsURL+"/"+evWeeklyA, coretest.Carol, map[string]any{"members": []string{coretest.Carol, coretest.Bob}})
	if status != 400 || !strings.Contains(out, "Cada persona debe ser miembro de la casa.") {
		t.Fatalf("update with member of B: %d %s", status, out)
	}
}

// Defaults and normalization: first color, no reminder, all-day days at
// 12:00 local, no repeat_until without repetition, members deduplicated.
func TestEventNormalized(t *testing.T) {
	w := calWorld(t, true, nil)
	a := newAPI(t, w)
	b := base(t)
	status, out := a.do(http.MethodPost, eventsURL, coretest.Alice, newEvent(t, map[string]any{
		"all_day": true, "start": b.String(), "end": b.AddDays(4).String(), "repeat_until": b.AddDays(30).String(),
		"members": []string{coretest.Carol, coretest.Carol},
	}))
	if status != 200 {
		t.Fatalf("create: %d %s", status, out)
	}
	var r struct {
		ID          string   `json:"id"`
		Start       string   `json:"start"`
		End         string   `json:"end"`
		RepeatUntil string   `json:"repeat_until"`
		Color       string   `json:"color"`
		Reminder    string   `json:"reminder"`
		Members     []string `json:"members"`
	}
	a.mustJSON(out, &r)
	if r.Start != noon(t, b) || r.End != noon(t, b.AddDays(4)) || r.RepeatUntil != "" || r.Color != "blue" || r.Reminder != "none" ||
		len(r.Members) != 1 || r.Members[0] != coretest.Carol {
		t.Fatalf("not normalized: %+v", r)
	}
	// A series: repeat_until is a day at 12:00 local.
	status, out = a.do(http.MethodPost, eventsURL, coretest.Alice, newEvent(t, map[string]any{"repeat": "daily", "repeat_until": b.AddDays(3).String()}))
	if status != 200 {
		t.Fatalf("create series: %d %s", status, out)
	}
	a.mustJSON(out, &r)
	if r.RepeatUntil != noon(t, b.AddDays(3)) {
		t.Fatalf("repeat_until = %s", r.RepeatUntil)
	}
}

// created_by/updated_by come from the session; created_by and household never
// change (not even to another house of the same user).
func TestEventAuthorship(t *testing.T) {
	w := calWorld(t, true, func(app core.App) error {
		enable(t, app, map[string]bool{coretest.HouseC: true})
		return nil
	})
	a := newAPI(t, w)
	status, out := a.do(http.MethodPost, eventsURL, coretest.Carol, newEvent(t, map[string]any{"created_by": coretest.Alice, "updated_by": coretest.Alice}))
	if status != 200 {
		t.Fatalf("create: %d %s", status, out)
	}
	var r struct {
		ID        string `json:"id"`
		CreatedBy string `json:"created_by"`
		UpdatedBy string `json:"updated_by"`
	}
	a.mustJSON(out, &r)
	if r.CreatedBy != coretest.Carol || r.UpdatedBy != coretest.Carol {
		t.Fatalf("authorship: %+v", r)
	}
	status, out = a.do(http.MethodPatch, eventsURL+"/"+r.ID, coretest.Alice, map[string]any{"title": "Otro", "created_by": coretest.Alice, "updated_by": coretest.Carol})
	if status != 200 {
		t.Fatalf("update: %d %s", status, out)
	}
	a.mustJSON(out, &r)
	if r.CreatedBy != coretest.Carol || r.UpdatedBy != coretest.Alice {
		t.Fatalf("authorship after update: %+v", r)
	}
	// Carol is a member of A and C (calendar enabled in both): no move.
	if status, out := a.do(http.MethodPatch, eventsURL+"/"+r.ID, coretest.Carol, map[string]any{"household": coretest.HouseC}); status != 404 {
		t.Fatalf("move to C: %d %s", status, out)
	}
	if ev := a.record("calendar_events", r.ID); ev.GetString("household") != coretest.HouseA {
		t.Fatal("event moved")
	}
}

// One event when an event is created, without its title; editing, "solo
// este" and deleting add nothing.
func TestEventActivity(t *testing.T) {
	w := calWorld(t, true, nil)
	a := newAPI(t, w)
	b := base(t)
	status, out := a.do(http.MethodPost, eventsURL, coretest.Carol, newEvent(t, map[string]any{"title": "Título privado"}))
	if status != 200 {
		t.Fatalf("create: %d %s", status, out)
	}
	events, err := a.app.FindAllRecords("activity", dbx.HashExp{"household": coretest.HouseA, "module_id": "calendar"})
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != 1 {
		t.Fatalf("events = %d, want 1", len(events))
	}
	e := events[0]
	if e.GetString("action") != "event_created" || e.GetString("actor") != coretest.Carol || e.GetString("ref_collection") != "calendar_events" ||
		e.GetString("summary") != "Ha añadido un evento" {
		t.Fatalf("event: %v", e.PublicExport())
	}
	a.do(http.MethodPatch, eventsURL+"/"+evWeeklyA, coretest.Alice, map[string]any{"title": "Piano"})
	a.do(http.MethodPut, occURL(coretest.HouseA, evWeeklyA, b), coretest.Alice, map[string]any{"title": "Piano especial"})
	a.do(http.MethodDelete, occURL(coretest.HouseA, evWeeklyA, b.AddDays(7)), coretest.Alice, nil)
	a.do(http.MethodDelete, eventsURL+"/"+evOnceA, coretest.Alice, nil)
	if n := a.count("activity", dbx.HashExp{"household": coretest.HouseA, "module_id": "calendar"}); n != 1 {
		t.Fatalf("events after editing = %d", n)
	}
}

// At most MaxEvents per household (a series counts as one).
func TestEventLimit(t *testing.T) {
	b := base(t)
	w := calWorld(t, true, func(app core.App) error {
		return app.RunInTransaction(func(tx core.App) error {
			c, err := tx.FindCollectionByNameOrId("calendar_events")
			if err != nil {
				return err
			}
			for range calendar.MaxEvents - 2 { // A already has 2
				r := core.NewRecord(c)
				r.Load(map[string]any{"household": coretest.HouseA, "title": "Relleno", "start": at(t, b, 9, 0), "end": at(t, b, 9, 0), "repeat": "none"})
				if err := tx.Save(r); err != nil {
					return err
				}
			}
			return nil
		})
	})
	a := newAPI(t, w)
	status, out := a.do(http.MethodPost, eventsURL, coretest.Alice, newEvent(t, nil))
	if status != 400 || !strings.Contains(out, "Esta casa ya tiene el máximo de 2000 eventos.") {
		t.Fatalf("over the limit: %d %s", status, out)
	}
	// Other houses are not affected.
	if status, out := a.do(http.MethodPost, eventsURL, coretest.Bob, newEvent(t, map[string]any{"household": coretest.HouseB})); status != 200 {
		t.Fatalf("create in B: %d %s", status, out)
	}
}

// Whoever leaves the household stays in the events they were in ("Antiguo
// miembro") but cannot be added again while not a member.
func TestFormerMemberStays(t *testing.T) {
	w := calWorld(t, true, nil)
	a := newAPI(t, w)
	m, err := a.app.FindRecordById("memberships", coretest.MembershipCarolA)
	if err != nil {
		t.Fatal(err)
	}
	if err := a.app.Delete(m); err != nil {
		t.Fatal(err)
	}
	status, out := a.do(http.MethodPatch, eventsURL+"/"+evWeeklyA, coretest.Alice, map[string]any{"title": "Piano"})
	if status != 200 || !strings.Contains(out, coretest.Carol) {
		t.Fatalf("edit with former member: %d %s", status, out)
	}
	status, out = a.do(http.MethodPatch, eventsURL+"/"+evOnceA, coretest.Alice, map[string]any{"members": []string{coretest.Carol}})
	if status != 400 || !strings.Contains(out, "Cada persona debe ser miembro de la casa.") {
		t.Fatalf("add former member: %d %s", status, out)
	}
}

// A huge members list is rejected before any per-person work (records API
// and "solo este").
func TestEventManyMembersRejectedFast(t *testing.T) {
	w := calWorld(t, true, nil)
	a := newAPI(t, w)
	ids := make([]string, 10000)
	for i := range ids {
		ids[i] = fmt.Sprintf("u%014d", i)
	}
	started := time.Now()
	for _, r := range []struct{ method, url string }{
		{http.MethodPost, eventsURL},
		{http.MethodPatch, eventsURL + "/" + evWeeklyA},
		{http.MethodPut, occURL(coretest.HouseA, evWeeklyA, base(t))},
	} {
		body := map[string]any{"members": ids}
		if r.method == http.MethodPost {
			body = newEvent(t, body)
		}
		status, out := a.do(r.method, r.url, coretest.Alice, body)
		if status != 400 || !strings.Contains(out, "Como máximo 20 personas por evento.") {
			t.Fatalf("%s %s: %d %s", r.method, r.url, status, out)
		}
	}
	if d := time.Since(started); d > 5*time.Second {
		t.Fatalf("took %s", d)
	}
	if n := a.count("calendar_exceptions", nil); n != 0 {
		t.Fatalf("exceptions = %d", n)
	}
}
