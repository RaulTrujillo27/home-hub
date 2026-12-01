package calendar

import (
	"time"
)

// Day is a calendar day of the household (a civil date, no time nor zone).
// All-day events and repeat_until are saved as 12:00 of the day in the
// household's timezone, converted to UTC (like chores and expenses): noon
// never changes day with a DST change.
type Day struct{ t time.Time } // 00:00 UTC of the date

// NewDay builds a day; out-of-range values are normalized like time.Date.
func NewDay(y int, m time.Month, d int) Day { return Day{time.Date(y, m, d, 0, 0, 0, 0, time.UTC)} }

// DayIn is the day of instant t in loc.
func DayIn(t time.Time, loc *time.Location) Day {
	y, m, d := t.In(loc).Date()
	return NewDay(y, m, d)
}

// ParseDay reads a strict "YYYY-MM-DD".
func ParseDay(s string) (Day, bool) {
	t, err := time.Parse(time.DateOnly, s)
	if err != nil {
		return Day{}, false
	}
	return Day{t}, true
}

// String is "YYYY-MM-DD".
func (d Day) String() string { return d.t.Format(time.DateOnly) }

// Date returns the year, month and day.
func (d Day) Date() (int, time.Month, int) { return d.t.Date() }

// AddDays moves n calendar days.
func (d Day) AddDays(n int) Day { return Day{d.t.AddDate(0, 0, n)} }

// AddYears moves n years (29 February becomes 1 March in common years).
func (d Day) AddYears(n int) Day { return Day{d.t.AddDate(n, 0, 0)} }

// Before reports whether d is an earlier day than o.
func (d Day) Before(o Day) bool { return d.t.Before(o.t) }

// After reports whether d is a later day than o.
func (d Day) After(o Day) bool { return d.t.After(o.t) }

// IsZero reports whether d is the zero Day.
func (d Day) IsZero() bool { return d.t.IsZero() }

// Stored is how a day is saved: 12:00 of the day in loc, in UTC.
func (d Day) Stored(loc *time.Location) time.Time {
	return wallTime(loc, d, 12, 0, 0, 0)
}

// Midnight is the instant the day starts in loc.
func (d Day) Midnight(loc *time.Location) time.Time { return wallTime(loc, d, 0, 0, 0, 0) }

// daysBetween is the number of days from a to b (negative if b is earlier).
func daysBetween(a, b Day) int { return int(b.t.Sub(a.t).Hours() / 24) }

// monthsBetween is the number of calendar months from a's month to b's.
func monthsBetween(a, b Day) int {
	return (b.t.Year()-a.t.Year())*12 + int(b.t.Month()) - int(a.t.Month())
}

// lastOfMonth is the number of days of month m of year y.
func lastOfMonth(y int, m time.Month) int { return time.Date(y, m+1, 0, 0, 0, 0, 0, time.UTC).Day() }

// clampedDay is day dd of month m of year y, or the last day of that month
// when it has fewer days (31 → 30 in April, 29 February → 28 in common years).
func clampedDay(y int, m time.Month, dd int) Day {
	first := time.Date(y, m, 1, 0, 0, 0, 0, time.UTC) // normalizes m
	return NewDay(first.Year(), first.Month(), min(dd, lastOfMonth(first.Year(), first.Month())))
}

// wallTime is the instant of the local wall time h:mi:s.ns of day d in loc,
// resolved deterministically around DST changes (time.Date does not promise
// which one it picks):
//   - ambiguous time (autumn overlap): the first of the two instants;
//   - nonexistent time (spring gap): moved forward by the length of the gap
//     (02:30 → 03:30 when clocks jump from 02:00 to 03:00).
func wallTime(loc *time.Location, d Day, h, mi, s, ns int) time.Time {
	y, m, dd := d.Date()
	w := time.Date(y, m, dd, h, mi, s, ns, time.UTC) // the wall time read as UTC
	// Offsets in force well before and well after that wall time (zone
	// offsets are within ±14 h and transitions are far more than 2 days apart).
	_, before := w.Add(-26 * time.Hour).In(loc).Zone()
	_, after := w.Add(26 * time.Hour).In(loc).Zone()
	var best time.Time
	found := false
	for _, off := range []int{before, after} {
		t := w.Add(-time.Duration(off) * time.Second)
		lt := t.In(loc)
		ly, lm, ld := lt.Date()
		if ly == y && lm == m && ld == dd && lt.Hour() == h && lt.Minute() == mi && lt.Second() == s {
			if !found || t.Before(best) {
				best, found = t, true
			}
		}
	}
	if found {
		return best.UTC()
	}
	// In a gap: read with the offset before it, which lands after the jump.
	return w.Add(-time.Duration(before) * time.Second).UTC()
}

// lastDayOf is the last local day an event from start to end covers: an
// event that ends exactly at midnight does not cover the next day.
func lastDayOf(start, end time.Time, loc *time.Location) Day {
	if end.After(start) {
		return DayIn(end.Add(-time.Nanosecond), loc)
	}
	return DayIn(start, loc)
}
