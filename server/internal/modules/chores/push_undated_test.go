package chores_test

import (
	"testing"
	"time"

	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tests"

	"github.com/raultrujillo27/home-hub/server/internal/core/coretest"
	"github.com/raultrujillo27/home-hub/server/internal/modules/chores"
)

const typeUndated = "chores.undated"

// undatedWorld: like todayWorld (Erin in A, Dave in B, households "Casa
// A/B/C" in tz, chores enabled everywhere), with undated tasks:
//   - A "Pintar los radiadores": Alice.
//   - A "Arreglar la persiana": Alice and Carol.
//   - A "Ordenar el trastero": anyone.
//   - A "Pausada": Carol, paused.
//   - A "Hecha": Erin, done.
//   - A "Barrer": every day, anyone, due on day d (never in the weekly notice).
//   - B "Secreto de B": Dave.
func undatedWorld(t *testing.T, tz string, d chores.Day) *coretest.World {
	t.Helper()
	loc, err := time.LoadLocation(tz)
	if err != nil {
		t.Fatal(err)
	}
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
		once := func(house, title string, fields map[string]any) {
			data := map[string]any{"household": house, "title": title, "repeat": "once", "assign_mode": "anyone"}
			for k, v := range fields {
				data[k] = v
			}
			coretest.Save(t, app, "chores_tasks", "", data)
		}
		people := func(ids ...string) map[string]any {
			return map[string]any{"assign_mode": "fixed", "assignees": ids, "assignee": ids[0]}
		}
		once(coretest.HouseA, "Pintar los radiadores", people(coretest.Alice))
		once(coretest.HouseA, "Arreglar la persiana", people(coretest.Alice, coretest.Carol))
		once(coretest.HouseA, "Ordenar el trastero", nil)
		p := people(coretest.Carol)
		p["paused"] = true
		once(coretest.HouseA, "Pausada", p)
		h := people(erin)
		h["done"] = true
		once(coretest.HouseA, "Hecha", h)
		once(coretest.HouseB, "Secreto de B", people(dave))
		coretest.Save(t, app, "chores_tasks", "", map[string]any{
			"household": coretest.HouseA, "title": "Barrer", "repeat": "every_days", "interval_days": 1, "assign_mode": "anyone",
			"due_on": d.Stored(loc).Format("2006-01-02 15:04:05.000Z"),
		})
		return nil
	})
	w.Register = register
	return w
}

func undatedApp(t *testing.T, w *coretest.World, now time.Time) (*tests.TestApp, *coretest.Clock) {
	return todayApp(t, w, now)
}

func sendUndated(t testing.TB, app core.App, clock *coretest.Clock, now time.Time) []coretest.Push {
	t.Helper()
	clock.Set(now)
	if err := chores.SendUndated(app, now); err != nil {
		t.Fatalf("undated at %s: %v", now, err)
	}
	return coretest.Pushes(t, app, typeUndated)
}

// E: Monday 10:00 local; one per person, house and week; recipients are the
// people of each pending undated task plus everyone for "anyone"; paused,
// done and dated tasks are left out.
func TestUndatedWeekly(t *testing.T) {
	for _, tz := range []string{"Europe/Madrid", "Australia/Sydney"} {
		t.Run(tz, func(t *testing.T) {
			loc, err := time.LoadLocation(tz)
			if err != nil {
				t.Fatal(err)
			}
			monday := chores.NewDay(2026, 12, 7)
			w := undatedWorld(t, tz, monday)
			ten := time.Date(2026, 12, 7, 10, 0, 0, 0, loc)
			app, clock := undatedApp(t, w, ten.Add(-time.Hour))

			if ps := sendUndated(t, app, clock, ten.Add(-time.Minute)); len(ps) != 0 {
				t.Fatalf("09:59: %d", len(ps))
			}
			ps := sendUndated(t, app, clock, ten)
			got := byUser(ps)
			want := map[string]string{
				coretest.Alice: "Tienes 3 tareas pendientes: Arreglar la persiana, Ordenar el trastero y 1 más",
				coretest.Carol: "Tienes 2 tareas pendientes: Arreglar la persiana y Ordenar el trastero",
				erin:           "Tienes 1 tarea pendiente: Ordenar el trastero",
				dave:           "Tienes 1 tarea pendiente: Secreto de B",
			}
			if len(ps) != len(want) {
				t.Fatalf("pushes = %+v", ps)
			}
			for user, body := range want {
				if p, ok := got[user]; !ok || p.Body != body {
					t.Fatalf("%s: %+v, want %q", user, p, body)
				}
			}
			a := got[coretest.Alice]
			if a.Title != "Casa A · Tareas sin fecha" || a.URL != "/h/"+coretest.HouseA+"/chores" || a.Household != coretest.HouseA ||
				a.Key != "undated:"+coretest.HouseA+":2026-12-07" || a.Topic != "chores-undated-"+coretest.HouseA {
				t.Fatalf("alice push = %+v", a)
			}
			if want := time.Date(2026, 12, 13, 23, 59, 0, 0, loc); !a.ExpiresAt.Equal(want) {
				t.Fatalf("expires = %s, want %s", a.ExpiresAt, want)
			}
			if dv := got[dave]; dv.Household != coretest.HouseB || dv.Title != "Casa B · Tareas sin fecha" {
				t.Fatalf("dave push = %+v", dv)
			}
			if _, ok := got[coretest.Bob]; ok {
				t.Fatal("Bob has no undated tasks but got a notice")
			}

			// Idempotent through the window, up to 12:59; nothing on Tuesday.
			for _, at := range []time.Duration{time.Minute, time.Hour, 2*time.Hour + 59*time.Minute, 24 * time.Hour} {
				if n := len(sendUndated(t, app, clock, ten.Add(at))); n != len(want) {
					t.Fatalf("+%s: %d", at, n)
				}
			}
			// Next Monday: a new one per person.
			next := time.Date(2026, 12, 14, 10, 0, 0, 0, loc)
			ps = sendUndated(t, app, clock, next)
			if len(ps) != 2*len(want) {
				t.Fatalf("next week: %d", len(ps))
			}
			for _, p := range ps[len(want):] {
				if p.Key != "undated:"+p.Household+":2026-12-14" {
					t.Fatalf("next-week key %q", p.Key)
				}
			}
		})
	}
}

// Recovered until 13:00 after a restart; not later, nor on other days.
func TestUndatedRecoversUntilOne(t *testing.T) {
	loc, err := time.LoadLocation("Europe/Madrid")
	if err != nil {
		t.Fatal(err)
	}
	w := undatedWorld(t, "Europe/Madrid", chores.NewDay(2026, 12, 7))
	app, clock := undatedApp(t, w, time.Date(2026, 12, 7, 8, 0, 0, 0, loc))
	if n := len(sendUndated(t, app, clock, time.Date(2026, 12, 7, 12, 59, 0, 0, loc))); n != 4 {
		t.Fatalf("12:59: %d", n)
	}
	app, clock = undatedApp(t, w, time.Date(2026, 12, 7, 8, 0, 0, 0, loc))
	for _, at := range []time.Time{
		time.Date(2026, 12, 7, 13, 0, 0, 0, loc), time.Date(2026, 12, 8, 10, 0, 0, 0, loc),
		time.Date(2026, 12, 6, 10, 0, 0, 0, loc), time.Date(2026, 12, 13, 11, 0, 0, 0, loc),
	} {
		if n := len(sendUndated(t, app, clock, at)); n != 0 {
			t.Fatalf("%s: %d", at, n)
		}
	}
}

// 10:00 local on the Mondays after the clocks change.
func TestUndatedDaylightSaving(t *testing.T) {
	cases := []struct {
		tz   string
		utc  time.Time // Monday 10:00 local in UTC
		date string
	}{
		{"Europe/Madrid", time.Date(2026, 3, 30, 8, 0, 0, 0, time.UTC), "2026-03-30"},
		{"Europe/Madrid", time.Date(2026, 10, 26, 9, 0, 0, 0, time.UTC), "2026-10-26"},
		{"Australia/Sydney", time.Date(2026, 4, 6, 0, 0, 0, 0, time.UTC), "2026-04-06"},
		{"Australia/Sydney", time.Date(2026, 10, 4, 23, 0, 0, 0, time.UTC), "2026-10-05"},
	}
	for _, c := range cases {
		t.Run(c.tz+" "+c.date, func(t *testing.T) {
			d, _ := chores.ParseDay(c.date)
			w := undatedWorld(t, c.tz, d)
			app, clock := undatedApp(t, w, c.utc.Add(-2*time.Hour))
			if n := len(sendUndated(t, app, clock, c.utc.Add(-time.Minute))); n != 0 {
				t.Fatalf("a minute before 10:00: %d", n)
			}
			ps := sendUndated(t, app, clock, c.utc)
			if len(ps) != 4 || byUser(ps)[coretest.Alice].Key != "undated:"+coretest.HouseA+":"+c.date {
				t.Fatalf("at 10:00: %+v", ps)
			}
		})
	}
}

// Preference off: skipped; module off: nothing for that house. D3: the
// morning summary never lists undated tasks.
func TestUndatedRespectsModuleAndPreference(t *testing.T) {
	loc, err := time.LoadLocation("Europe/Madrid")
	if err != nil {
		t.Fatal(err)
	}
	monday := chores.NewDay(2026, 12, 7)
	w := undatedWorld(t, "Europe/Madrid", monday)
	app, clock := undatedApp(t, w, time.Date(2026, 12, 7, 8, 0, 0, 0, loc))
	r, err := app.FindFirstRecordByFilter("household_modules", "household = {:h} && module_id = 'chores'", map[string]any{"h": coretest.HouseB})
	if err != nil {
		t.Fatal(err)
	}
	r.Set("enabled", false)
	if err := app.Save(r); err != nil {
		t.Fatal(err)
	}
	coretest.Save(t, app, "push_preferences", "", map[string]any{"user": erin, "type": typeUndated, "enabled": false})
	ps := sendUndated(t, app, clock, time.Date(2026, 12, 7, 10, 0, 0, 0, loc))
	if len(ps) != 3 {
		t.Fatalf("pushes = %+v", ps)
	}
	for _, p := range ps {
		if p.Household == coretest.HouseB {
			t.Fatalf("B with chores off: %+v", p)
		}
		if p.User == erin && p.Status != "skipped" {
			t.Fatalf("erin: %+v", p)
		}
	}

	today := sendToday(t, app, clock, time.Date(2026, 12, 7, 9, 0, 0, 0, loc))
	for _, p := range today {
		if p.Body != "Hoy te toca 1 tarea: Barrer" {
			t.Fatalf("morning summary with undated tasks: %+v", p)
		}
	}
	if len(today) != 3 {
		t.Fatalf("morning summaries = %d", len(today))
	}
}
