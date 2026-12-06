package assistant

import (
	"testing"
	"time"
)

func madrid(t testing.TB) *time.Location {
	t.Helper()
	loc, err := time.LoadLocation("Europe/Madrid")
	if err != nil {
		t.Fatal(err)
	}
	return loc
}

// at is a wall time in Madrid.
func at(t testing.TB, s string) time.Time {
	t.Helper()
	v, err := time.ParseInLocation("2006-01-02 15:04", s, madrid(t))
	if err != nil {
		t.Fatal(err)
	}
	return v
}

// CA-3: relative dates resolved in Go with an injected clock. 2027-03-24 is
// a Wednesday; clocks change on Sunday 2027-03-28.
func TestResolveDay(t *testing.T) {
	cases := []struct {
		now, expr, want string // want "" = not resolved
	}{
		{"2027-03-24 10:00", "hoy", "2027-03-24"},
		{"2027-03-24 10:00", "esta tarde", "2027-03-24"},
		{"2027-03-24 10:00", "esta mañana", "2027-03-24"},
		{"2027-03-24 10:00", "hoy por la noche", "2027-03-24"},
		{"2027-03-24 10:00", "mañana", "2027-03-25"},
		{"2027-03-24 10:00", "Mañana por la tarde", "2027-03-25"},
		{"2027-03-24 10:00", "pasado mañana", "2027-03-26"},
		{"2027-03-24 10:00", "pasao manana", "2027-03-26"},
		// D8: the weekday said that same day is next week's.
		{"2027-03-24 10:00", "miércoles", "2027-03-31"},
		{"2027-03-24 10:00", "el miercoles", "2027-03-31"},
		{"2027-03-24 10:00", "jueves", "2027-03-25"},
		{"2027-03-24 10:00", "el próximo viernes", "2027-03-26"},
		{"2027-03-24 10:00", "este viernes", "2027-03-26"},
		{"2027-03-24 10:00", "martes", "2027-03-30"},
		{"2027-03-24 10:00", "lunes que viene", "2027-03-29"},
		{"2027-03-24 10:00", "domingo", "2027-03-28"},
		{"2027-03-24 10:00", "el jueves de la semana que viene", "2027-04-01"},
		{"2027-03-24 10:00", "lunes de la próxima semana", "2027-03-29"},
		{"2027-03-24 10:00", "fin de semana", "2027-03-27"},
		{"2027-03-28 10:00", "el finde", "2027-03-28"},
		// Day of the month: today included, else the next month that has it.
		{"2027-03-24 10:00", "día 24", "2027-03-24"},
		{"2027-03-24 10:00", "día 15", "2027-04-15"},
		{"2027-03-24 10:00", "el 31", "2027-03-31"},
		{"2027-04-02 10:00", "día 31", "2027-05-31"},
		{"2027-03-24 10:00", "día 32", ""},
		// Day and month: this year, or the next one if it already passed.
		{"2027-03-24 10:00", "3 de marzo", "2028-03-03"},
		{"2027-03-24 10:00", "24 de marzo", "2027-03-24"},
		{"2027-03-24 10:00", "el 3 de Abril", "2027-04-03"},
		{"2027-03-24 10:00", "día 12 de diciembre", "2027-12-12"},
		{"2027-03-24 10:00", "29 de febrero", "2028-02-29"},
		{"2028-03-01 10:00", "29 de febrero", "2032-02-29"},
		{"2027-03-24 10:00", "31 de abril", ""},
		{"2027-03-24 10:00", "3 de marzo de 2028", "2028-03-03"},
		{"2027-03-24 10:00", "1 de enero de 2027", ""},
		{"2027-03-24 10:00", "3 de brumario", ""},
		{"2027-03-24 10:00", "2027-04-02", "2027-04-02"},
		{"2027-03-24 10:00", "2027-02-30", ""},
		{"2027-03-24 10:00", "2026-04-02", ""},
		{"2027-03-24 10:00", "5/4", "2027-04-05"},
		{"2027-03-24 10:00", "5/4/2027", "2027-04-05"},
		{"2027-03-24 10:00", "1/2", "2028-02-01"},
		{"2027-03-24 10:00", "semana que viene", ""},
		{"2027-03-24 10:00", "lunes y viernes", ""},
		{"2027-03-24 10:00", "luego", ""},
		{"2027-03-24 10:00", "", ""},
	}
	for _, c := range cases {
		got, ok := resolveDay(c.expr, todayIn(at(t, c.now), madrid(t)))
		gs := ""
		if ok {
			gs = dayString(got)
		}
		if gs != c.want {
			t.Errorf("%s: resolveDay(%q) = %q, want %q", c.now, c.expr, gs, c.want)
		}
	}
}

// Today is the household's day, also around midnight and DST changes.
func TestTodayInHouseholdZone(t *testing.T) {
	loc := madrid(t)
	cases := []struct {
		utc, want string
	}{
		{"2027-03-27T23:30:00Z", "2027-03-28"}, // 00:30 CET
		{"2027-03-28T00:30:00Z", "2027-03-28"}, // 01:30 CET, before the jump
		{"2027-03-28T01:30:00Z", "2027-03-28"}, // 03:30 CEST, after it
		{"2027-03-28T22:30:00Z", "2027-03-29"}, // 00:30 CEST
		{"2027-10-30T22:30:00Z", "2027-10-31"}, // 00:30 CEST, the autumn change day
		{"2027-10-31T22:59:00Z", "2027-10-31"}, // 23:59 CET
		{"2027-10-31T23:00:00Z", "2027-11-01"},
	}
	for _, c := range cases {
		now, err := time.Parse(time.RFC3339, c.utc)
		if err != nil {
			t.Fatal(err)
		}
		if got := dayString(todayIn(now, loc)); got != c.want {
			t.Errorf("todayIn(%s) = %s, want %s", c.utc, got, c.want)
		}
		// "mañana" right after midnight in Madrid is the next local day.
		next, ok := resolveDay("mañana", todayIn(now, loc))
		want, _ := time.Parse(time.DateOnly, c.want)
		if !ok || !next.Equal(want.AddDate(0, 0, 1)) {
			t.Errorf("mañana at %s = %s", c.utc, dayString(next))
		}
	}
}

func TestRepeatFromDay(t *testing.T) {
	cases := []struct {
		day, text string
		every     string
		weekdays  []string
	}{
		{"sábados", "", "week", []string{"sábado"}},
		{"los jueves", "", "week", []string{"jueves"}},
		{"cada lunes", "", "week", []string{"lunes"}},
		{"todos los martes", "", "week", []string{"martes"}},
		{"jueves", "que Luis saque la basura los jueves", "week", []string{"jueves"}},
		{"sábado", "limpiamos los sábados", "week", []string{"sábado"}},
		{"lunes y viernes", "pone la lavadora los lunes y viernes", "week", []string{"lunes", "viernes"}},
		{"cada día", "", "day", nil},
		{"todos los días", "", "day", nil},
		{"a diario", "", "day", nil},
		{"jueves", "el jueves saca la basura", "", nil},
		{"mañana", "", "", nil},
		{"lunes y mañana", "los lunes", "", nil},
	}
	for _, c := range cases {
		r := repeatFromDay(c.day, c.text)
		if c.every == "" {
			if r != nil {
				t.Errorf("repeatFromDay(%q) = %+v, want none", c.day, r)
			}
			continue
		}
		if r == nil || r.Every != c.every || len(r.Weekdays) != len(c.weekdays) {
			t.Errorf("repeatFromDay(%q) = %+v, want %s %v", c.day, r, c.every, c.weekdays)
			continue
		}
		for i := range c.weekdays {
			if r.Weekdays[i] != c.weekdays[i] {
				t.Errorf("repeatFromDay(%q) weekdays = %v, want %v", c.day, r.Weekdays, c.weekdays)
			}
		}
	}
}
