package calendar_test

import (
	"errors"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tools/router"

	"github.com/raultrujillo27/home-hub/server/internal/core/coretest"
	"github.com/raultrujillo27/home-hub/server/internal/modules/calendar"
)

func apiErr(err error) (int, string) {
	var e *router.ApiError
	if errors.As(err, &e) {
		return e.Status, e.Message
	}
	return 0, ""
}

// sameFields are what makes an event: compared between Service and records API.
var sameFields = []string{"household", "title", "all_day", "start", "end", "members", "location", "notes", "color", "reminder", "repeat", "repeat_until", "created_by", "updated_by"}

func assertSameEvent(t *testing.T, a *api, svcID, apiID string) {
	t.Helper()
	got, want := a.record("calendar_events", svcID), a.record("calendar_events", apiID)
	if got == nil || want == nil {
		t.Fatalf("missing event: %v %v", got, want)
	}
	for _, f := range sameFields {
		if g, w := got.GetString(f), want.GetString(f); g != w {
			t.Errorf("field %s = %q, by the records API %q", f, g, w)
		}
	}
}

func (a *api) createViaAPI(user string, body map[string]any) string {
	a.t.Helper()
	status, out := a.do(http.MethodPost, eventsURL, user, body)
	if status != 200 {
		a.t.Fatalf("create: %d %s", status, out)
	}
	var rec struct{ ID string }
	a.mustJSON(out, &rec)
	return rec.ID
}

// #158: an event created by the Service is indistinguishable from one created
// by hand: same fields (local times in the household's zone, all-day at noon,
// defaults), author = actor, the same activity.
func TestServiceCreateEventsLikeByHand(t *testing.T) {
	w := calWorld(t, true, nil)
	a := newAPI(t, w)
	b := base(t)
	svc := calendar.NewService()

	ids, err := svc.CreateEvents(a.app, calendar.CreateEventsInput{
		HouseholdID: coretest.HouseA, ActorID: coretest.Carol,
		Events: []calendar.NewEvent{
			{Title: "  Cena con los abuelos ", StartDay: b.String(), StartTime: "21:00", EndTime: "23:00", Members: []string{coretest.Alice, coretest.Carol}, Notes: "Llevar postre"},
			{Title: "Excursión", AllDay: true, StartDay: b.String(), EndDay: b.AddDays(1).String()},
			{Title: "Piano", StartDay: b.String(), StartTime: "18:00", Repeat: calendar.RepeatWeekly, RepeatUntil: b.AddDays(28).String()},
			{Title: "Llamar", StartDay: b.String(), StartTime: "09:30"},
		},
	})
	if err != nil || len(ids) != 4 {
		t.Fatalf("CreateEvents = %v, %v", ids, err)
	}
	byHand := []map[string]any{
		{"household": coretest.HouseA, "title": "Cena con los abuelos", "all_day": false, "start": at(t, b, 21, 0), "end": at(t, b, 23, 0),
			"repeat": "none", "members": []string{coretest.Alice, coretest.Carol}, "notes": "Llevar postre"},
		{"household": coretest.HouseA, "title": "Excursión", "all_day": true, "start": b.String(), "end": b.AddDays(1).String(), "repeat": "none"},
		{"household": coretest.HouseA, "title": "Piano", "all_day": false, "start": at(t, b, 18, 0), "repeat": "weekly", "repeat_until": b.AddDays(28).String()},
		{"household": coretest.HouseA, "title": "Llamar", "all_day": false, "start": at(t, b, 9, 30), "repeat": "none"},
	}
	for i, body := range byHand {
		assertSameEvent(t, a, ids[i], a.createViaAPI(coretest.Carol, body))
	}
	r := a.record("calendar_events", ids[0])
	if r.GetString("created_by") != coretest.Carol || r.GetString("start") != at(t, b, 21, 0) {
		t.Fatalf("event = %v", r)
	}
	for _, id := range ids {
		ev, err := a.app.FindFirstRecordByFilter("activity", "household = {:h} && action = 'event_created' && ref_id = {:id}", dbx.Params{"h": coretest.HouseA, "id": id})
		if err != nil || ev.GetString("actor") != coretest.Carol || ev.GetString("module_id") != calendar.ID || ev.GetString("summary") != "Ha añadido un evento" {
			t.Fatalf("activity of %s: %v %v", id, err, ev)
		}
	}
}

// Daylight saving: a local time is read in the household's zone that day.
func TestServiceCreateEventsLocalTime(t *testing.T) {
	w := calWorld(t, true, nil)
	a := newAPI(t, w)
	ids, err := calendar.NewService().CreateEvents(a.app, calendar.CreateEventsInput{
		HouseholdID: coretest.HouseA, ActorID: coretest.Alice,
		Events: []calendar.NewEvent{
			{Title: "Verano", StartDay: "2027-07-01", StartTime: "17:00"},
			{Title: "Invierno", StartDay: "2027-01-15", StartTime: "17:00"},
			{Title: "Salto", StartDay: "2027-03-28", StartTime: "02:30"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	for i, want := range []string{"2027-07-01 15:00:00.000Z", "2027-01-15 16:00:00.000Z", "2027-03-28 01:30:00.000Z"} {
		if got := a.record("calendar_events", ids[i]).GetString("start"); got != want {
			t.Errorf("event %d start = %s, want %s", i, got, want)
		}
	}
}

func TestServiceCreateEventsValidation(t *testing.T) {
	w := calWorld(t, true, nil)
	a := newAPI(t, w)
	b := base(t).String()
	svc := calendar.NewService()
	ok := calendar.NewEvent{Title: "Dentista", StartDay: b, StartTime: "17:00"}
	cases := []struct {
		name string
		ev   calendar.NewEvent
		msg  string
	}{
		{"empty title", calendar.NewEvent{Title: " ", StartDay: b, StartTime: "17:00"}, "Evento 2: El título es obligatorio."},
		{"long title", calendar.NewEvent{Title: strings.Repeat("a", 101), StartDay: b, StartTime: "17:00"}, "Evento 2: El título no puede superar 100 caracteres."},
		{"no day", calendar.NewEvent{Title: "X", StartTime: "17:00"}, "Evento 2: La fecha no es válida."},
		{"bad day", calendar.NewEvent{Title: "X", StartDay: "2027-02-30", StartTime: "17:00"}, "Evento 2: La fecha no es válida."},
		{"timed without time", calendar.NewEvent{Title: "X", StartDay: b}, "Evento 2: La hora no es válida."},
		{"bad time", calendar.NewEvent{Title: "X", StartDay: b, StartTime: "25:00"}, "Evento 2: La hora no es válida."},
		{"bad end time", calendar.NewEvent{Title: "X", StartDay: b, StartTime: "17:00", EndTime: "5pm"}, "Evento 2: La hora no es válida."},
		{"end day without time", calendar.NewEvent{Title: "X", StartDay: b, StartTime: "17:00", EndDay: b}, "Evento 2: La hora no es válida."},
		{"all-day with time", calendar.NewEvent{Title: "X", AllDay: true, StartDay: b, StartTime: "17:00"}, "Evento 2: Un evento de todo el día no lleva hora."},
		{"end before start", calendar.NewEvent{Title: "X", StartDay: b, StartTime: "17:00", EndTime: "16:00"}, "Evento 2: El final no puede ser anterior al inicio."},
		{"bad repeat", calendar.NewEvent{Title: "X", StartDay: b, StartTime: "17:00", Repeat: "hourly"}, "Evento 2: La repetición no es válida."},
		{"bad until", calendar.NewEvent{Title: "X", StartDay: b, StartTime: "17:00", Repeat: calendar.RepeatDaily, RepeatUntil: "mañana"}, "Evento 2: La fecha no es válida."},
		{"until without repeat", calendar.NewEvent{Title: "X", StartDay: b, StartTime: "17:00", RepeatUntil: b}, "Evento 2: La fecha de fin solo se usa si el evento se repite."},
		{"person of another house", calendar.NewEvent{Title: "X", StartDay: b, StartTime: "17:00", Members: []string{coretest.Alice, coretest.Bob}}, "Evento 2: Cada persona debe ser miembro de la casa."},
		{"unknown person", calendar.NewEvent{Title: "X", StartDay: b, StartTime: "17:00", Members: []string{"nobody000000000"}}, "Evento 2: Cada persona debe ser miembro de la casa."},
		{"long notes", calendar.NewEvent{Title: "X", StartDay: b, StartTime: "17:00", Notes: strings.Repeat("n", 2001)}, "Evento 2: Las notas no pueden superar 2000 caracteres."},
	}
	before := a.count("calendar_events", nil)
	for _, c := range cases {
		in := calendar.CreateEventsInput{HouseholdID: coretest.HouseA, ActorID: coretest.Alice, Events: []calendar.NewEvent{ok, c.ev}}
		if status, msg := apiErr(svc.ValidateEvents(a.app, in)); status != 400 || msg != c.msg {
			t.Errorf("%s: ValidateEvents = %d %q, want 400 %q", c.name, status, msg, c.msg)
		}
		_, err := svc.CreateEvents(a.app, in)
		if status, msg := apiErr(err); status != 400 || msg != c.msg {
			t.Errorf("%s: CreateEvents = %d %q (%v), want 400 %q", c.name, status, msg, err, c.msg)
		}
	}
	for name, in := range map[string]calendar.CreateEventsInput{
		"none":     {HouseholdID: coretest.HouseA, ActorID: coretest.Alice},
		"too many": {HouseholdID: coretest.HouseA, ActorID: coretest.Alice, Events: slices.Repeat([]calendar.NewEvent{ok}, calendar.MaxCreateEvents+1)},
	} {
		if status, _ := apiErr(svc.ValidateEvents(a.app, in)); status != 400 {
			t.Errorf("%s: ValidateEvents status %d", name, status)
		}
		if _, err := svc.CreateEvents(a.app, in); func() int { s, _ := apiErr(err); return s }() != 400 {
			t.Errorf("%s: CreateEvents err %v", name, err)
		}
	}
	// Valid input: ValidateEvents saves nothing.
	if err := svc.ValidateEvents(a.app, calendar.CreateEventsInput{HouseholdID: coretest.HouseA, ActorID: coretest.Alice, Events: []calendar.NewEvent{ok, ok}}); err != nil {
		t.Fatalf("ValidateEvents valid: %v", err)
	}
	if a.count("calendar_events", nil) != before || a.count("activity", dbx.HashExp{"action": "event_created"}) != 0 {
		t.Fatal("rejected or validate-only calls saved something")
	}
}

// Isolation (#158): actor of another household, household without the
// module, module disabled → 403; people of another household → 400; nothing
// saved.
func TestServiceCreateEventsIsolation(t *testing.T) {
	w := calWorld(t, true, nil)
	a := newAPI(t, w)
	b := base(t).String()
	svc := calendar.NewService()
	ev := calendar.NewEvent{Title: "Intruso", StartDay: b, StartTime: "17:00"}
	in := func(house, actor string, evs ...calendar.NewEvent) calendar.CreateEventsInput {
		if len(evs) == 0 {
			evs = []calendar.NewEvent{ev}
		}
		return calendar.CreateEventsInput{HouseholdID: house, ActorID: actor, Events: evs}
	}
	before := a.count("calendar_events", nil)
	check := func(name string, c calendar.CreateEventsInput, status int) {
		t.Helper()
		if s, msg := apiErr(svc.ValidateEvents(a.app, c)); s != status {
			t.Errorf("%s: ValidateEvents = %d %q, want %d", name, s, msg, status)
		}
		_, err := svc.CreateEvents(a.app, c)
		if s, _ := apiErr(err); s != status {
			t.Errorf("%s: CreateEvents = %v, want %d", name, err, status)
		}
	}
	check("actor of B into A", in(coretest.HouseA, coretest.Bob), 403)
	check("actor of A into B", in(coretest.HouseB, coretest.Alice), 403)
	check("Carol into C (module off there)", in(coretest.HouseC, coretest.Carol), 403)
	check("platform admin without membership", in(coretest.HouseA, coretest.Admin), 403)
	check("unknown actor", in(coretest.HouseA, "nobody000000000"), 403)
	check("missing household", in("nohouse00000000", coretest.Alice), 403)
	check("person of B in A", in(coretest.HouseA, coretest.Alice, calendar.NewEvent{Title: "X", StartDay: b, StartTime: "17:00", Members: []string{coretest.Bob}}), 400)
	// Carol is in A and C: Bob (B) is not valid in A even from her.
	check("person of B via a member of two houses", in(coretest.HouseA, coretest.Carol, calendar.NewEvent{Title: "X", StartDay: b, StartTime: "17:00", Members: []string{coretest.Carol, coretest.Bob}}), 400)
	if status, _ := a.do(http.MethodPut, "/api/hub/households/"+coretest.HouseA+"/modules/calendar", coretest.Alice, map[string]any{"enabled": false}); status != 200 {
		t.Fatal("disable")
	}
	check("module disabled in A", in(coretest.HouseA, coretest.Alice), 403)
	if a.count("calendar_events", nil) != before || a.count("activity", dbx.HashExp{"action": "event_created"}) != 0 {
		t.Fatal("a rejected call saved something")
	}
}

// All or nothing: if one event fails, none is saved; inside the caller's
// transaction too.
func TestServiceCreateEventsAllOrNothing(t *testing.T) {
	w := calWorld(t, true, nil)
	a := newAPI(t, w)
	b := base(t).String()
	svc := calendar.NewService()
	before := a.count("calendar_events", nil)
	ok := calendar.NewEvent{Title: "Bien", StartDay: b, StartTime: "10:00"}
	_, err := svc.CreateEvents(a.app, calendar.CreateEventsInput{HouseholdID: coretest.HouseA, ActorID: coretest.Alice,
		Events: []calendar.NewEvent{ok, {Title: "Mal", StartDay: b, StartTime: "10:00", Members: []string{coretest.Bob}}}})
	if s, _ := apiErr(err); s != 400 || a.count("calendar_events", nil) != before {
		t.Fatalf("partial save: %v", err)
	}
	// Inside a caller's transaction that fails later: rolled back.
	boom := errors.New("caller failed")
	err = a.app.RunInTransaction(func(tx core.App) error {
		if _, err := svc.CreateEvents(tx, calendar.CreateEventsInput{HouseholdID: coretest.HouseA, ActorID: coretest.Alice, Events: []calendar.NewEvent{ok}}); err != nil {
			return err
		}
		return boom
	})
	if !errors.Is(err, boom) || a.count("calendar_events", nil) != before {
		t.Fatalf("transaction: %v, events %d", err, a.count("calendar_events", nil))
	}
}

// The cap of the household holds for the Service too.
func TestServiceCreateEventsCap(t *testing.T) {
	bd := base(t)
	const left = 2
	w := calWorld(t, true, func(app core.App) error {
		return app.RunInTransaction(func(tx core.App) error {
			c, err := tx.FindCollectionByNameOrId("calendar_events")
			if err != nil {
				return err
			}
			for range calendar.MaxEvents - 2 - left { // A already has 2
				r := core.NewRecord(c)
				r.Load(map[string]any{"household": coretest.HouseA, "title": "Relleno", "start": at(t, bd, 9, 0), "end": at(t, bd, 9, 0), "repeat": "none"})
				if err := tx.Save(r); err != nil {
					return err
				}
			}
			return nil
		})
	})
	a := newAPI(t, w)
	b := bd.String()
	svc := calendar.NewService()
	n := a.count("calendar_events", dbx.HashExp{"household": coretest.HouseA})
	many := slices.Repeat([]calendar.NewEvent{{Title: "X", StartDay: b, StartTime: "10:00"}}, left+1)
	over := calendar.CreateEventsInput{HouseholdID: coretest.HouseA, ActorID: coretest.Alice, Events: many}
	want := "Esta casa ya tiene el máximo de 2000 eventos."
	if s, msg := apiErr(svc.ValidateEvents(a.app, over)); s != 400 || !strings.Contains(msg, want) {
		t.Fatalf("ValidateEvents over cap: %d %q", s, msg)
	}
	_, err := svc.CreateEvents(a.app, over)
	if s, msg := apiErr(err); s != 400 || !strings.Contains(msg, want) {
		t.Fatalf("CreateEvents over cap: %v", err)
	}
	if a.count("calendar_events", dbx.HashExp{"household": coretest.HouseA}) != n {
		t.Fatal("over the cap saved something")
	}
	// Exactly up to the cap is fine.
	over.Events = many[:left]
	if _, err := svc.CreateEvents(a.app, over); err != nil {
		t.Fatalf("up to the cap: %v", err)
	}
}

// Push: the same notice as an event created by hand, to the people involved
// minus the actor.
func TestServiceCreateEventsPush(t *testing.T) {
	loc := loadLoc(t, "Europe/Madrid")
	now := time.Date(2026, 12, 1, 10, 0, 0, 0, loc)
	w := pushWorld(t, "Europe/Madrid")
	app, _ := pushApp(t, w, now)
	ids, err := calendar.NewService().CreateEvents(app, calendar.CreateEventsInput{HouseholdID: coretest.HouseA, ActorID: coretest.Alice,
		Events: []calendar.NewEvent{{Title: "Cena con los abuelos", StartDay: "2026-12-10", StartTime: "18:00", Members: []string{coretest.Alice, coretest.Carol}}}})
	if err != nil {
		t.Fatal(err)
	}
	ps := filterKey(coretest.Pushes(t, app, typeCreated), "event:"+ids[0])
	wantUsers(t, "service", ps, coretest.Carol)
	if ps[0].Title != "Casa A · Nuevo evento" || ps[0].Body != "Cena con los abuelos · jue 10 dic, 18:00" {
		t.Fatalf("push = %+v", ps[0])
	}
}
