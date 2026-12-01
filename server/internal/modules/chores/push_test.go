package chores_test

import (
	"slices"
	"testing"
	"time"

	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tests"

	"github.com/raultrujillo27/home-hub/server/internal/core/coretest"
	"github.com/raultrujillo27/home-hub/server/internal/modules/chores"
)

const (
	erin      = "usererin0000000" // second member of A
	dave      = "userdave0000000" // second member of B
	typeToday = "chores.today"
)

// todayWorld: chores enabled in A, B and C; households "Casa A/B/C" in tz;
// Erin in A, Dave in B. Tasks (all every day, active) for local day d:
//   - A "Sacar la basura": turns Alice → Carol, Alice's turn, due d.
//   - A "Regar": fixed to Carol, due d.
//   - A "Barrer": anyone, due d.
//   - A "Fregar": fixed to Alice, due d-1 (overdue).
//   - A "Pausada": anyone, paused.
//   - A "Mañana": anyone, due d+1.
//   - B "Secreto de B": fixed to Dave, due d. Bob has nothing.
func todayWorld(t *testing.T, tz string, d chores.Day) *coretest.World {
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
		task := func(house, title string, due chores.Day, fields map[string]any) {
			data := map[string]any{
				"household": house, "title": title, "repeat": "every_days", "interval_days": 1,
				"due_on": due.Stored(loc).Format("2006-01-02 15:04:05.000Z"), "created_by": coretest.Alice, "updated_by": coretest.Alice,
			}
			for k, v := range fields {
				data[k] = v
			}
			coretest.Save(t, app, "chores_tasks", "", data)
		}
		task(coretest.HouseA, "Sacar la basura", d, map[string]any{
			"assign_mode": "rotation", "rotation": []string{coretest.Alice, coretest.Carol}, "turn": coretest.Alice,
		})
		task(coretest.HouseA, "Regar", d, map[string]any{"assign_mode": "fixed", "assignee": coretest.Carol})
		task(coretest.HouseA, "Barrer", d, map[string]any{"assign_mode": "anyone"})
		task(coretest.HouseA, "Fregar", d.AddDays(-1), map[string]any{"assign_mode": "fixed", "assignee": coretest.Alice})
		task(coretest.HouseA, "Pausada", d, map[string]any{"assign_mode": "anyone", "paused": true})
		task(coretest.HouseA, "Mañana", d.AddDays(1), map[string]any{"assign_mode": "anyone"})
		task(coretest.HouseB, "Secreto de B", d, map[string]any{
			"assign_mode": "fixed", "assignee": dave, "created_by": coretest.Bob, "updated_by": coretest.Bob,
		})
		return nil
	})
	w.Register = register
	return w
}

func todayApp(t *testing.T, w *coretest.World, now time.Time) (*tests.TestApp, *coretest.Clock) {
	t.Helper()
	app := w.App(t)
	t.Cleanup(app.Cleanup)
	_, clock := coretest.EnablePush(app, now)
	return app, clock
}

func sendToday(t testing.TB, app core.App, clock *coretest.Clock, now time.Time) []coretest.Push {
	t.Helper()
	clock.Set(now)
	if err := chores.SendToday(app, now); err != nil {
		t.Fatalf("today at %s: %v", now, err)
	}
	return coretest.Pushes(t, app, typeToday)
}

func byUser(ps []coretest.Push) map[string]coretest.Push {
	out := map[string]coretest.Push{}
	for _, p := range ps {
		out[p.User] = p
	}
	return out
}

func TestTodaySummary(t *testing.T) {
	for _, tz := range []string{"Europe/Madrid", "Australia/Sydney"} {
		t.Run(tz, func(t *testing.T) {
			loc, err := time.LoadLocation(tz)
			if err != nil {
				t.Fatal(err)
			}
			d := chores.NewDay(2026, 12, 3)
			w := todayWorld(t, tz, d)
			nine := time.Date(2026, 12, 3, 9, 0, 0, 0, loc)
			app, clock := todayApp(t, w, nine.Add(-time.Hour))

			if ps := sendToday(t, app, clock, nine.Add(-time.Minute)); len(ps) != 0 {
				t.Fatalf("08:59: %d", len(ps))
			}
			ps := sendToday(t, app, clock, nine)
			got := byUser(ps)
			if len(ps) != 4 {
				t.Fatalf("pushes = %+v", ps)
			}
			want := map[string]string{
				coretest.Alice: "Hoy te tocan 3 tareas: Fregar, Barrer y 1 más (1 atrasada)",
				coretest.Carol: "Hoy te tocan 2 tareas: Barrer y Regar",
				erin:           "Hoy te toca 1 tarea: Barrer",
				dave:           "Hoy te toca 1 tarea: Secreto de B",
			}
			for user, body := range want {
				p, ok := got[user]
				if !ok || p.Body != body {
					t.Fatalf("%s: %+v, want body %q", user, p, body)
				}
			}
			a := got[coretest.Alice]
			if a.Title != "Casa A · Tareas de hoy" || a.URL != "/h/"+coretest.HouseA+"/chores" ||
				a.Key != "today:"+coretest.HouseA+":2026-12-03" || a.Topic != "chores-"+coretest.HouseA || a.Household != coretest.HouseA {
				t.Fatalf("alice push = %+v", a)
			}
			if want := time.Date(2026, 12, 3, 23, 59, 0, 0, loc); !a.ExpiresAt.Equal(want) {
				t.Fatalf("expires = %s, want %s", a.ExpiresAt, want)
			}
			// Isolation: Dave's comes from B with B's name; Bob (nothing) and
			// Carol in C (no tasks) get nothing.
			if dv := got[dave]; dv.Household != coretest.HouseB || dv.Title != "Casa B · Tareas de hoy" {
				t.Fatalf("dave push = %+v", dv)
			}
			if _, ok := got[coretest.Bob]; ok {
				t.Fatal("Bob has no tasks but got a summary")
			}
			for _, p := range ps {
				if p.User == coretest.Carol && p.Household != coretest.HouseA {
					t.Fatalf("Carol got a summary of %s", p.Household)
				}
			}

			// The rest of the morning: no duplicates; up to 11:59.
			for _, at := range []time.Duration{time.Minute, time.Hour, 2*time.Hour + 59*time.Minute} {
				if n := len(sendToday(t, app, clock, nine.Add(at))); n != 4 {
					t.Fatalf("+%s: %d", at, n)
				}
			}
			// Next day at 09:00: a new summary per person (new local date).
			next := time.Date(2026, 12, 4, 9, 0, 0, 0, loc)
			ps = sendToday(t, app, clock, next)
			if len(ps) <= 4 {
				t.Fatalf("next day: %d", len(ps))
			}
			for _, p := range ps[4:] {
				if p.Key != "today:"+p.Household+":2026-12-04" {
					t.Fatalf("next-day key %q", p.Key)
				}
			}
		})
	}
}

func TestTodayRecoversUntilNoon(t *testing.T) {
	loc, err := time.LoadLocation("Europe/Madrid")
	if err != nil {
		t.Fatal(err)
	}
	d := chores.NewDay(2026, 12, 3)
	w := todayWorld(t, "Europe/Madrid", d)

	app, clock := todayApp(t, w, time.Date(2026, 12, 3, 8, 0, 0, 0, loc))
	if n := len(sendToday(t, app, clock, time.Date(2026, 12, 3, 11, 59, 0, 0, loc))); n != 4 {
		t.Fatalf("11:59: %d", n)
	}
	app, clock = todayApp(t, w, time.Date(2026, 12, 3, 8, 0, 0, 0, loc))
	for _, at := range []time.Time{time.Date(2026, 12, 3, 12, 0, 0, 0, loc), time.Date(2026, 12, 3, 23, 0, 0, 0, loc), time.Date(2026, 12, 4, 8, 59, 0, 0, loc)} {
		if n := len(sendToday(t, app, clock, at)); n != 0 {
			t.Fatalf("%s: %d", at, n)
		}
	}
}

// 09:00 local on the days the clocks change.
func TestTodayDaylightSaving(t *testing.T) {
	cases := []struct {
		tz   string
		day  chores.Day
		utc  time.Time // 09:00 local in UTC
		date string
	}{
		{"Europe/Madrid", chores.NewDay(2026, 3, 29), time.Date(2026, 3, 29, 7, 0, 0, 0, time.UTC), "2026-03-29"},
		{"Europe/Madrid", chores.NewDay(2026, 10, 25), time.Date(2026, 10, 25, 8, 0, 0, 0, time.UTC), "2026-10-25"},
		{"Australia/Sydney", chores.NewDay(2026, 4, 5), time.Date(2026, 4, 4, 23, 0, 0, 0, time.UTC), "2026-04-05"},
		{"Australia/Sydney", chores.NewDay(2026, 10, 4), time.Date(2026, 10, 3, 22, 0, 0, 0, time.UTC), "2026-10-04"},
	}
	for _, c := range cases {
		t.Run(c.tz+" "+c.date, func(t *testing.T) {
			w := todayWorld(t, c.tz, c.day)
			app, clock := todayApp(t, w, c.utc.Add(-2*time.Hour))
			if n := len(sendToday(t, app, clock, c.utc.Add(-time.Minute))); n != 0 {
				t.Fatalf("a minute before 09:00: %d", n)
			}
			ps := sendToday(t, app, clock, c.utc)
			if len(ps) != 4 {
				t.Fatalf("at 09:00: %d", len(ps))
			}
			keys := []string{}
			for _, p := range ps {
				keys = append(keys, p.Key)
			}
			if !slices.Contains(keys, "today:"+coretest.HouseA+":"+c.date) {
				t.Fatalf("keys = %v", keys)
			}
		})
	}
}

func TestTodayRespectsModuleAndPreference(t *testing.T) {
	loc, err := time.LoadLocation("Europe/Madrid")
	if err != nil {
		t.Fatal(err)
	}
	w := todayWorld(t, "Europe/Madrid", chores.NewDay(2026, 12, 3))
	app, clock := todayApp(t, w, time.Date(2026, 12, 3, 8, 0, 0, 0, loc))
	// Module off in B: nothing for B; Erin turned the type off: skipped.
	r, err := app.FindFirstRecordByFilter("household_modules", "household = {:h} && module_id = 'chores'", map[string]any{"h": coretest.HouseB})
	if err != nil {
		t.Fatal(err)
	}
	r.Set("enabled", false)
	if err := app.Save(r); err != nil {
		t.Fatal(err)
	}
	coretest.Save(t, app, "push_preferences", "", map[string]any{"user": erin, "type": typeToday, "enabled": false})
	ps := sendToday(t, app, clock, time.Date(2026, 12, 3, 9, 0, 0, 0, loc))
	for _, p := range ps {
		if p.Household == coretest.HouseB {
			t.Fatalf("B with chores off: %+v", p)
		}
		if p.User == erin && p.Status != "skipped" {
			t.Fatalf("erin: %+v", p)
		}
	}
}
