package calendar_test

import (
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tests"
	"github.com/pocketbase/pocketbase/tools/types"

	"github.com/raultrujillo27/home-hub/server/internal/core/coretest"
	"github.com/raultrujillo27/home-hub/server/internal/modules/calendar"
)

// Push fixtures: Erin is a second member of A (besides Alice and Carol) and
// Dave a second member of B (besides Bob), so that a notice of B has someone
// to reach.
const (
	erin = "usererin0000000"
	dave = "userdave0000000"

	typeCreated  = "calendar.event_created"
	typeReminder = "calendar.reminder"
)

// pushWorld: calendar enabled in A, B and C, households named "Casa A/B/C"
// in timezone tz, Erin in A and Dave in B. No events.
func pushWorld(t *testing.T, tz string) *coretest.World {
	t.Helper()
	w := coretest.NewWorld(t, func(app core.App) error {
		coretest.AddUser(t, app, erin, "Erin")
		coretest.AddUser(t, app, dave, "Dave")
		coretest.Save(t, app, "memberships", "", map[string]any{"user": erin, "household": coretest.HouseA, "role": "member"})
		coretest.Save(t, app, "memberships", "", map[string]any{"user": dave, "household": coretest.HouseB, "role": "member"})
		for h, name := range map[string]string{coretest.HouseA: "Casa A", coretest.HouseB: "Casa B", coretest.HouseC: "Casa C"} {
			r, err := app.FindRecordById("households", h)
			if err != nil {
				return err
			}
			r.Set("name", name)
			r.Set("timezone", tz)
			if err := app.Save(r); err != nil {
				return err
			}
		}
		enable(t, app, map[string]bool{coretest.HouseA: true, coretest.HouseB: true, coretest.HouseC: true})
		return nil
	})
	w.Register = register
	return w
}

func loadLoc(t testing.TB, tz string) *time.Location {
	t.Helper()
	loc, err := time.LoadLocation(tz)
	if err != nil {
		t.Fatal(err)
	}
	return loc
}

// pushApp is a test app of w with push on and the clock at now.
func pushApp(t *testing.T, w *coretest.World, now time.Time) (*tests.TestApp, *coretest.Clock) {
	t.Helper()
	app := w.App(t)
	t.Cleanup(app.Cleanup)
	_, clock := coretest.EnablePush(app, now)
	return app, clock
}

// seedEvent saves an event in house (hooks run) whose last change was at
// updated, and returns its id. Defaults: single, timed, by Alice.
func seedEvent(t testing.TB, app core.App, house string, fields map[string]any, updated time.Time) string {
	t.Helper()
	c, err := app.FindCollectionByNameOrId("calendar_events")
	if err != nil {
		t.Fatal(err)
	}
	r := core.NewRecord(c)
	r.Load(map[string]any{
		"household": house, "title": "Dentista", "all_day": false, "repeat": "none", "reminder": "none",
		"created_by": coretest.Alice, "updated_by": coretest.Alice,
	})
	r.Load(fields)
	if err := app.Save(r); err != nil {
		t.Fatalf("seed event: %v", err)
	}
	setUpdated(t, app, "calendar_events", r.Id, updated)
	return r.Id
}

func setUpdated(t testing.TB, app core.App, collection, id string, at time.Time) {
	t.Helper()
	_, err := app.NonconcurrentDB().NewQuery("UPDATE {{" + collection + "}} SET [[updated]] = {:u} WHERE [[id]] = {:id}").
		Bind(dbx.Params{"u": at.UTC().Format(types.DefaultDateLayout), "id": id}).Execute()
	if err != nil {
		t.Fatal(err)
	}
}

func dbStamp(t time.Time) string { return t.UTC().Format(types.DefaultDateLayout) }

// remindAt runs the reminder scheduler at now (the notify clock too).
func remindAt(t testing.TB, app core.App, clock *coretest.Clock, now time.Time) {
	t.Helper()
	clock.Set(now)
	if err := calendar.SendReminders(app, now); err != nil {
		t.Fatalf("reminders at %s: %v", now, err)
	}
}

func usersOf(ps []coretest.Push) []string {
	out := coretest.PushUsers(ps)
	slices.Sort(out)
	return out
}

func wantUsers(t testing.TB, label string, ps []coretest.Push, want ...string) {
	t.Helper()
	slices.Sort(want)
	if got := usersOf(ps); !slices.Equal(got, want) {
		t.Fatalf("%s: recipients %v, want %v", label, got, want)
	}
}

// assertLockScreenSafe: no place, notes, ids of other households.
func assertLockScreenSafe(t testing.TB, ps []coretest.Push, forbidden ...string) {
	t.Helper()
	for _, p := range ps {
		text := p.Title + "|" + p.Body + "|" + p.URL + "|" + p.Tag
		for _, f := range forbidden {
			if strings.Contains(text, f) {
				t.Fatalf("lock screen text %q contains %q", text, f)
			}
		}
	}
}

func TestEventCreatedNotice(t *testing.T) {
	loc := loadLoc(t, "Europe/Madrid")
	now := time.Date(2026, 12, 1, 10, 0, 0, 0, loc)
	w := pushWorld(t, "Europe/Madrid")
	a := newAPI(t, w)
	app := a.app
	coretest.EnablePush(app, now)

	start := time.Date(2026, 12, 10, 18, 0, 0, 0, loc) // jueves
	create := func(fields map[string]any) string {
		t.Helper()
		body := map[string]any{
			"household": coretest.HouseA, "title": "Cena con los abuelos", "all_day": false,
			"start": dbStamp(start), "end": dbStamp(start.Add(2 * time.Hour)), "repeat": "none",
			"location": "Calle Secreta 7", "notes": "Nota privada",
		}
		for k, v := range fields {
			body[k] = v
		}
		status, out := a.do(http.MethodPost, eventsURL, coretest.Alice, body)
		if status != 200 {
			t.Fatalf("create: %d %s", status, out)
		}
		var rec struct{ ID string }
		a.mustJSON(out, &rec)
		return rec.ID
	}

	// With people involved: them, minus the creator (Erin is not involved).
	ev1 := create(map[string]any{"members": []string{coretest.Alice, coretest.Carol}})
	ps := coretest.Pushes(t, app, typeCreated)
	wantUsers(t, "involved", ps, coretest.Carol)
	p := ps[0]
	if p.Title != "Casa A · Nuevo evento" || p.Body != "Cena con los abuelos · jue 10 dic, 18:00" {
		t.Fatalf("text = %q / %q", p.Title, p.Body)
	}
	if p.URL != "/h/"+coretest.HouseA+"/calendar" || p.Key != "event:"+ev1 || p.Household != coretest.HouseA || p.Status != "pending" {
		t.Fatalf("push = %+v", p)
	}
	if !p.ExpiresAt.Equal(now.Add(24 * time.Hour)) {
		t.Fatalf("expires = %s", p.ExpiresAt)
	}
	assertLockScreenSafe(t, ps, "Calle Secreta", "Nota privada")

	// Without people: the whole household minus the creator.
	ev2 := create(map[string]any{"title": "Limpieza general"})
	wantUsers(t, "no members", filterKey(coretest.Pushes(t, app, typeCreated), "event:"+ev2), coretest.Carol, erin)

	// Only the creator involved: nobody.
	ev3 := create(map[string]any{"members": []string{coretest.Alice}})
	wantUsers(t, "only creator", filterKey(coretest.Pushes(t, app, typeCreated), "event:"+ev3))

	// All-day event: the day, no time.
	ev4 := create(map[string]any{"title": "Excursión", "all_day": true, "start": "2026-12-12", "end": "2026-12-12", "members": []string{coretest.Carol}})
	ps = filterKey(coretest.Pushes(t, app, typeCreated), "event:"+ev4)
	if len(ps) != 1 || ps[0].Body != "Excursión · sáb 12 dic (todo el día)" {
		t.Fatalf("all-day = %+v", ps)
	}

	// A repeating event gives a single notice; editing gives none.
	ev5 := create(map[string]any{"title": "Piano", "repeat": "weekly", "members": []string{coretest.Carol}})
	if n := len(filterKey(coretest.Pushes(t, app, typeCreated), "event:"+ev5)); n != 1 {
		t.Fatalf("repeating notices = %d", n)
	}
	before := len(coretest.Pushes(t, app, typeCreated))
	status, out := a.do(http.MethodPatch, eventsURL+"/"+ev5, coretest.Alice, map[string]any{"title": "Piano y canto"})
	if status != 200 {
		t.Fatalf("edit: %d %s", status, out)
	}
	if n := len(coretest.Pushes(t, app, typeCreated)); n != before {
		t.Fatalf("edit published %d notices", n-before)
	}

	// An event that already ended and does not repeat: no notice.
	past := time.Date(2026, 11, 20, 18, 0, 0, 0, loc)
	ev6 := create(map[string]any{"start": dbStamp(past), "end": dbStamp(past.Add(time.Hour)), "members": []string{coretest.Carol}})
	if n := len(filterKey(coretest.Pushes(t, app, typeCreated), "event:"+ev6)); n != 0 {
		t.Fatalf("past event notices = %d", n)
	}
	// A past repeating one does notify (it comes back).
	ev7 := create(map[string]any{"start": dbStamp(past), "end": dbStamp(past.Add(time.Hour)), "repeat": "weekly", "members": []string{coretest.Carol}})
	if n := len(filterKey(coretest.Pushes(t, app, typeCreated), "event:"+ev7)); n != 1 {
		t.Fatalf("past repeating notices = %d", n)
	}
}

func TestEventCreatedIsolation(t *testing.T) {
	loc := loadLoc(t, "Europe/Madrid")
	now := time.Date(2026, 12, 1, 10, 0, 0, 0, loc)
	w := pushWorld(t, "Europe/Madrid")
	app, _ := pushApp(t, w, now)
	start := time.Date(2026, 12, 10, 18, 0, 0, 0, loc)

	// Bob creates in B without people: only Dave; nobody of A nor Carol (A+C).
	seedEvent(t, app, coretest.HouseB, map[string]any{
		"title": "Secreto de B", "start": dbStamp(start), "end": dbStamp(start), "created_by": coretest.Bob, "updated_by": coretest.Bob,
	}, now)
	ps := coretest.Pushes(t, app, typeCreated)
	wantUsers(t, "B", ps, dave)
	if ps[0].Household != coretest.HouseB || !strings.HasPrefix(ps[0].Title, "Casa B · ") {
		t.Fatalf("B push = %+v", ps[0])
	}

	// Carol (A+C) creates in C: nobody else is in C, so nothing; never to A.
	seedEvent(t, app, coretest.HouseC, map[string]any{
		"start": dbStamp(start), "end": dbStamp(start), "created_by": coretest.Carol, "updated_by": coretest.Carol,
	}, now)
	if n := len(coretest.Pushes(t, app, typeCreated)); n != 1 {
		t.Fatalf("C published %d notices", n-1)
	}
}

func filterKey(ps []coretest.Push, key string) []coretest.Push {
	var out []coretest.Push
	for _, p := range ps {
		if p.Key == key {
			out = append(out, p)
		}
	}
	return out
}

func filterPrefix(ps []coretest.Push, prefix string) []coretest.Push {
	var out []coretest.Push
	for _, p := range ps {
		if strings.HasPrefix(p.Key, prefix) {
			out = append(out, p)
		}
	}
	return out
}

func reminderKey(event, day string, start time.Time, reminder string) string {
	return fmt.Sprintf("reminder:%s:%s:%s:%s", event, day, dbStamp(start), reminder)
}

func TestRemindersTimed(t *testing.T) {
	loc := loadLoc(t, "Europe/Madrid")
	start := time.Date(2026, 12, 10, 18, 0, 0, 0, loc)
	created := start.Add(-7 * 24 * time.Hour)
	cases := []struct {
		reminder string
		at       time.Time
		body     string
	}{
		{"10m", start.Add(-10 * time.Minute), "Cena · hoy, 18:00"},
		{"1h", start.Add(-time.Hour), "Cena · hoy, 18:00"},
		{"1d", start.AddDate(0, 0, -1), "Cena · mañana, 18:00"},
	}
	w := pushWorld(t, "Europe/Madrid")
	for _, c := range cases {
		t.Run(c.reminder, func(t *testing.T) {
			app, clock := pushApp(t, w, created)
			ev := seedEvent(t, app, coretest.HouseA, map[string]any{
				"title": "Cena", "start": dbStamp(start), "end": dbStamp(start.Add(time.Hour)), "reminder": c.reminder,
				"members": []string{coretest.Alice, coretest.Carol}, "location": "Calle Secreta 7", "notes": "Nota privada",
			}, created)

			remindAt(t, app, clock, c.at.Add(-time.Minute))
			if n := len(coretest.Pushes(t, app, typeReminder)); n != 0 {
				t.Fatalf("a minute early: %d", n)
			}
			remindAt(t, app, clock, c.at)
			ps := coretest.Pushes(t, app, typeReminder)
			// The creator is involved, so she is reminded too.
			wantUsers(t, "reminder", ps, coretest.Alice, coretest.Carol)
			p := ps[0]
			if p.Title != "Casa A · Recordatorio" || p.Body != c.body {
				t.Fatalf("text = %q / %q", p.Title, p.Body)
			}
			if p.Key != reminderKey(ev, "2026-12-10", start, c.reminder) || p.Urgency != "high" ||
				!p.ExpiresAt.Equal(start) || p.URL != "/h/"+coretest.HouseA+"/calendar" {
				t.Fatalf("push = %+v", p)
			}
			assertLockScreenSafe(t, ps, "Calle Secreta", "Nota privada")
			// The next minutes (the window) never duplicate.
			remindAt(t, app, clock, c.at.Add(time.Minute))
			remindAt(t, app, clock, c.at.Add(14*time.Minute))
			if n := len(coretest.Pushes(t, app, typeReminder)); n != 2 {
				t.Fatalf("after window: %d deliveries", n)
			}
		})
	}
}

func TestReminderLateWindowAndStarted(t *testing.T) {
	loc := loadLoc(t, "Europe/Madrid")
	start := time.Date(2026, 12, 10, 18, 0, 0, 0, loc)
	created := start.Add(-48 * time.Hour)
	w := pushWorld(t, "Europe/Madrid")

	t.Run("14 minutes late is sent", func(t *testing.T) {
		app, clock := pushApp(t, w, created)
		seedEvent(t, app, coretest.HouseA, map[string]any{"start": dbStamp(start), "end": dbStamp(start), "reminder": "1h"}, created)
		remindAt(t, app, clock, start.Add(-time.Hour+14*time.Minute))
		if n := len(coretest.Pushes(t, app, typeReminder)); n != 3 {
			t.Fatalf("deliveries = %d, want 3 (whole house)", n)
		}
	})
	t.Run("15 minutes late is not", func(t *testing.T) {
		app, clock := pushApp(t, w, created)
		seedEvent(t, app, coretest.HouseA, map[string]any{"start": dbStamp(start), "end": dbStamp(start), "reminder": "1h"}, created)
		remindAt(t, app, clock, start.Add(-time.Hour+15*time.Minute))
		if n := len(coretest.Pushes(t, app, typeReminder)); n != 0 {
			t.Fatalf("deliveries = %d", n)
		}
	})
	t.Run("event already started", func(t *testing.T) {
		app, clock := pushApp(t, w, created)
		seedEvent(t, app, coretest.HouseA, map[string]any{"start": dbStamp(start), "end": dbStamp(start.Add(time.Hour)), "reminder": "10m"}, created)
		remindAt(t, app, clock, start)
		remindAt(t, app, clock, start.Add(time.Minute))
		if n := len(coretest.Pushes(t, app, typeReminder)); n != 0 {
			t.Fatalf("deliveries = %d", n)
		}
	})
	t.Run("created after the reminder time", func(t *testing.T) {
		app, clock := pushApp(t, w, created)
		// Created 5 minutes before it starts: the 10-minute one is not sent.
		seedEvent(t, app, coretest.HouseA, map[string]any{"start": dbStamp(start), "end": dbStamp(start), "reminder": "10m"}, start.Add(-5*time.Minute))
		remindAt(t, app, clock, start.Add(-5*time.Minute))
		remindAt(t, app, clock, start.Add(-time.Minute))
		if n := len(coretest.Pushes(t, app, typeReminder)); n != 0 {
			t.Fatalf("deliveries = %d", n)
		}
	})
	t.Run("no reminder", func(t *testing.T) {
		app, clock := pushApp(t, w, created)
		seedEvent(t, app, coretest.HouseA, map[string]any{"start": dbStamp(start), "end": dbStamp(start), "reminder": "none"}, created)
		for _, d := range []time.Duration{24 * time.Hour, time.Hour, 10 * time.Minute, 0} {
			remindAt(t, app, clock, start.Add(-d))
		}
		if n := len(coretest.Pushes(t, app, typeReminder)); n != 0 {
			t.Fatalf("deliveries = %d", n)
		}
	})
}

func TestReminderAllDay(t *testing.T) {
	for _, tz := range []string{"Europe/Madrid", "Australia/Sydney"} {
		t.Run(tz, func(t *testing.T) {
			loc := loadLoc(t, tz)
			w := pushWorld(t, tz)
			at := time.Date(2026, 12, 9, 20, 0, 0, 0, loc) // 20:00 the day before
			app, clock := pushApp(t, w, at.Add(-72*time.Hour))
			ev := seedEvent(t, app, coretest.HouseA, map[string]any{
				"title": "Excursión", "all_day": true, "start": "2026-12-10", "end": "2026-12-11", "reminder": "1d",
				"members": []string{coretest.Carol},
			}, at.Add(-72*time.Hour))
			remindAt(t, app, clock, at.Add(-time.Minute))
			if n := len(coretest.Pushes(t, app, typeReminder)); n != 0 {
				t.Fatalf("19:59: %d", n)
			}
			remindAt(t, app, clock, at)
			ps := coretest.Pushes(t, app, typeReminder)
			wantUsers(t, "all-day", ps, coretest.Carol)
			noon := time.Date(2026, 12, 10, 12, 0, 0, 0, loc)
			if ps[0].Body != "Excursión · mañana (todo el día)" || ps[0].Key != reminderKey(ev, "2026-12-10", noon, "1d") {
				t.Fatalf("push = %+v", ps[0])
			}
		})
	}
}

// Daylight saving: "1d" is the same local time the day before (23 or 25 h
// before across the change); 10m and 1h are plain durations.
func TestRemindersDaylightSaving(t *testing.T) {
	cases := []struct {
		name, tz string
		start    [5]int // y, m, d, h, min (local)
		reminder string
		at       [5]int // expected local reminder time
		gap      time.Duration
		allDay   bool
	}{
		{"Madrid spring 1d", "Europe/Madrid", [5]int{2026, 3, 29, 10, 0}, "1d", [5]int{2026, 3, 28, 10, 0}, 23 * time.Hour, false},
		{"Madrid autumn 1d", "Europe/Madrid", [5]int{2026, 10, 25, 10, 0}, "1d", [5]int{2026, 10, 24, 10, 0}, 25 * time.Hour, false},
		{"Madrid autumn all-day", "Europe/Madrid", [5]int{2026, 10, 25, 12, 0}, "1d", [5]int{2026, 10, 24, 20, 0}, 17 * time.Hour, true},
		{"Madrid spring 1h across the jump", "Europe/Madrid", [5]int{2026, 3, 29, 3, 30}, "1h", [5]int{2026, 3, 29, 1, 30}, time.Hour, false},
		{"Sydney autumn 1d", "Australia/Sydney", [5]int{2026, 4, 5, 9, 0}, "1d", [5]int{2026, 4, 4, 9, 0}, 25 * time.Hour, false},
		{"Sydney autumn all-day", "Australia/Sydney", [5]int{2026, 4, 5, 12, 0}, "1d", [5]int{2026, 4, 4, 20, 0}, 17 * time.Hour, true},
		{"Sydney spring 1d", "Australia/Sydney", [5]int{2026, 10, 4, 9, 0}, "1d", [5]int{2026, 10, 3, 9, 0}, 23 * time.Hour, false},
		{"Sydney spring 10m", "Australia/Sydney", [5]int{2026, 10, 4, 3, 5}, "10m", [5]int{2026, 10, 4, 1, 55}, 10 * time.Minute, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			loc := loadLoc(t, c.tz)
			start := time.Date(c.start[0], time.Month(c.start[1]), c.start[2], c.start[3], c.start[4], 0, 0, loc)
			want := time.Date(c.at[0], time.Month(c.at[1]), c.at[2], c.at[3], c.at[4], 0, 0, loc)
			if got := start.Sub(want); got != c.gap {
				t.Fatalf("fixture: gap %s, want %s (no daylight change?)", got, c.gap)
			}
			w := pushWorld(t, c.tz)
			created := want.Add(-72 * time.Hour)
			app, clock := pushApp(t, w, created)
			fields := map[string]any{"start": dbStamp(start), "end": dbStamp(start.Add(time.Hour)), "reminder": c.reminder, "members": []string{coretest.Carol}}
			if c.allDay {
				day := start.Format(time.DateOnly)
				fields = map[string]any{"all_day": true, "start": day, "end": day, "reminder": c.reminder, "members": []string{coretest.Carol}}
			}
			seedEvent(t, app, coretest.HouseA, fields, created)
			remindAt(t, app, clock, want.Add(-time.Minute))
			// A naive "24 h before" would fire here.
			remindAt(t, app, clock, start.Add(-24*time.Hour))
			if n := len(coretest.Pushes(t, app, typeReminder)); n != 0 && start.Add(-24*time.Hour).Before(want) {
				t.Fatalf("early: %d", n)
			}
			remindAt(t, app, clock, want)
			if ps := coretest.Pushes(t, app, typeReminder); len(ps) != 1 || ps[0].User != coretest.Carol {
				t.Fatalf("at %s: %+v", want, ps)
			}
		})
	}
}

func TestReminderMovedAndSeries(t *testing.T) {
	loc := loadLoc(t, "Europe/Madrid")
	start := time.Date(2026, 12, 10, 18, 0, 0, 0, loc)
	created := start.Add(-72 * time.Hour)
	w := pushWorld(t, "Europe/Madrid")

	t.Run("moving rearms", func(t *testing.T) {
		app, clock := pushApp(t, w, created)
		ev := seedEvent(t, app, coretest.HouseA, map[string]any{
			"start": dbStamp(start), "end": dbStamp(start), "reminder": "10m", "members": []string{coretest.Carol},
		}, created)
		remindAt(t, app, clock, start.Add(-10*time.Minute))
		// Moved an hour later, 9 minutes before the old start.
		moved := start.Add(time.Hour)
		r, err := app.FindRecordById("calendar_events", ev)
		if err != nil {
			t.Fatal(err)
		}
		r.Set("start", dbStamp(moved))
		r.Set("end", dbStamp(moved))
		if err := app.Save(r); err != nil {
			t.Fatal(err)
		}
		setUpdated(t, app, "calendar_events", ev, start.Add(-9*time.Minute))
		remindAt(t, app, clock, moved.Add(-11*time.Minute))
		remindAt(t, app, clock, moved.Add(-10*time.Minute))
		ps := coretest.Pushes(t, app, typeReminder)
		if len(ps) != 2 || ps[0].Key != reminderKey(ev, "2026-12-10", start, "10m") || ps[1].Key != reminderKey(ev, "2026-12-10", moved, "10m") {
			t.Fatalf("pushes = %+v", ps)
		}
	})

	t.Run("series: cancelled occurrence and moved occurrence", func(t *testing.T) {
		app, clock := pushApp(t, w, created)
		ev := seedEvent(t, app, coretest.HouseA, map[string]any{
			"title": "Piano", "start": dbStamp(start), "end": dbStamp(start.Add(time.Hour)), "repeat": "daily",
			"reminder": "10m", "members": []string{coretest.Carol},
		}, created)
		if err := calendar.CancelOccurrence(app, coretest.HouseA, ev, "2026-12-11", coretest.Alice, created); err != nil {
			t.Fatal(err)
		}
		ex, err := calendar.EditOccurrence(app, coretest.HouseA, ev, "2026-12-12", map[string]any{
			"start": dbStamp(start.AddDate(0, 0, 2).Add(time.Hour)), "end": dbStamp(start.AddDate(0, 0, 2).Add(2 * time.Hour)),
		}, coretest.Alice, created)
		if err != nil {
			t.Fatal(err)
		}
		setUpdated(t, app, "calendar_exceptions", ex.Id, created)

		for d := 0; d < 3; d++ {
			for _, h := range []time.Duration{0, time.Hour} {
				remindAt(t, app, clock, start.AddDate(0, 0, d).Add(h-10*time.Minute))
			}
		}
		ps := coretest.Pushes(t, app, typeReminder)
		var keys []string
		for _, p := range ps {
			keys = append(keys, p.Key)
		}
		want := []string{
			reminderKey(ev, "2026-12-10", start, "10m"),
			reminderKey(ev, "2026-12-12", start.AddDate(0, 0, 2).Add(time.Hour), "10m"),
		}
		if !slices.Equal(keys, want) {
			t.Fatalf("keys = %v, want %v", keys, want)
		}
	})

	t.Run("edited occurrence just before uses its own last change", func(t *testing.T) {
		app, clock := pushApp(t, w, created)
		ev := seedEvent(t, app, coretest.HouseA, map[string]any{
			"title": "Piano", "start": dbStamp(start), "end": dbStamp(start.Add(time.Hour)), "repeat": "daily",
			"reminder": "10m", "members": []string{coretest.Carol},
		}, created)
		ex, err := calendar.EditOccurrence(app, coretest.HouseA, ev, "2026-12-10", map[string]any{"title": "Piano (aula 2)"}, coretest.Alice, created)
		if err != nil {
			t.Fatal(err)
		}
		setUpdated(t, app, "calendar_exceptions", ex.Id, start.Add(-5*time.Minute))
		remindAt(t, app, clock, start.Add(-5*time.Minute))
		if n := len(coretest.Pushes(t, app, typeReminder)); n != 0 {
			t.Fatalf("deliveries = %d", n)
		}
	})
}

func TestRemindersIsolation(t *testing.T) {
	loc := loadLoc(t, "Europe/Madrid")
	start := time.Date(2026, 12, 10, 18, 0, 0, 0, loc)
	created := start.Add(-72 * time.Hour)
	w := pushWorld(t, "Europe/Madrid")
	app, clock := pushApp(t, w, created)
	// B without people → Bob and Dave. C without people → Carol only (her C).
	seedEvent(t, app, coretest.HouseB, map[string]any{
		"title": "Secreto de B", "start": dbStamp(start), "end": dbStamp(start), "reminder": "10m",
		"created_by": coretest.Bob, "updated_by": coretest.Bob,
	}, created)
	seedEvent(t, app, coretest.HouseC, map[string]any{
		"title": "Cosa de C", "start": dbStamp(start), "end": dbStamp(start), "reminder": "10m",
		"created_by": coretest.Carol, "updated_by": coretest.Carol,
	}, created)
	remindAt(t, app, clock, start.Add(-10*time.Minute))
	ps := coretest.Pushes(t, app, typeReminder)
	for _, p := range ps {
		switch p.Household {
		case coretest.HouseB:
			if p.User != coretest.Bob && p.User != dave {
				t.Fatalf("B notice to %s", p.User)
			}
			if !strings.HasPrefix(p.Title, "Casa B") || strings.Contains(p.Body, "Cosa de C") {
				t.Fatalf("B text %q / %q", p.Title, p.Body)
			}
		case coretest.HouseC:
			if p.User != coretest.Carol || strings.Contains(p.Body, "Secreto de B") {
				t.Fatalf("C notice %+v", p)
			}
		default:
			t.Fatalf("notice of %s", p.Household)
		}
	}
	wantUsers(t, "all", ps, coretest.Bob, dave, coretest.Carol)
}
