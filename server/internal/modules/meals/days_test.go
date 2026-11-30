package meals_test

import (
	"testing"
	"time"

	"github.com/raultrujillo27/home-hub/server/internal/modules/meals"
)

func loadLoc(t testing.TB, name string) *time.Location {
	t.Helper()
	loc, err := time.LoadLocation(name)
	if err != nil {
		t.Fatal(err)
	}
	return loc
}

func TestWeekStartsOnMonday(t *testing.T) {
	for in, want := range map[string]string{
		"2026-11-30": "2026-11-30", // Monday
		"2026-12-06": "2026-11-30", // Sunday
		"2026-12-02": "2026-11-30",
		"2027-01-01": "2026-12-28", // across the year
	} {
		d, ok := meals.ParseDay(in)
		if !ok {
			t.Fatalf("ParseDay(%q)", in)
		}
		if got := d.Monday().String(); got != want {
			t.Errorf("Monday of %s = %s, want %s", in, got, want)
		}
	}
	for _, bad := range []string{"", "2026-13-01", "2026-11-31", "30/11/2026", "2026-11-30T00:00:00Z"} {
		if _, ok := meals.ParseDay(bad); ok {
			t.Errorf("ParseDay(%q) must fail", bad)
		}
	}
}

// A day is stored as 12:00 local in UTC, also on DST change days, and reads
// back as the same day.
func TestDayStoredAcrossDST(t *testing.T) {
	madrid := loadLoc(t, "Europe/Madrid")
	for in, want := range map[string]string{
		"2026-03-28": "2026-03-28T11:00:00Z", // CET
		"2026-03-29": "2026-03-29T10:00:00Z", // DST starts at 02:00: CEST
		"2026-10-24": "2026-10-24T10:00:00Z", // CEST
		"2026-10-25": "2026-10-25T11:00:00Z", // DST ends at 03:00: CET
	} {
		d, _ := meals.ParseDay(in)
		s := d.Stored(madrid)
		if got := s.Format(time.RFC3339); got != want {
			t.Errorf("Stored(%s) = %s, want %s", in, got, want)
		}
		if back := meals.DayIn(s, madrid).String(); back != in {
			t.Errorf("DayIn(Stored(%s)) = %s", in, back)
		}
	}
	// Far from UTC: noon local is still that day.
	auckland := loadLoc(t, "Pacific/Auckland")
	d, _ := meals.ParseDay("2026-11-30")
	if s := d.Stored(auckland); s.Format(time.RFC3339) != "2026-11-29T23:00:00Z" || meals.DayIn(s, auckland) != d {
		t.Fatalf("Auckland stored = %s", s.Format(time.RFC3339))
	}
}
