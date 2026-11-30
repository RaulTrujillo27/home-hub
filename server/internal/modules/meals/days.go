package meals

import "time"

// Day is a calendar day of the household (a civil date, no time nor zone).
// A menu entry saves it in day as 12:00 of that day in the household's
// timezone, converted to UTC (like expenses and chores): noon never changes
// day with a DST change. Reading uses the household's current timezone.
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

// AddDays moves n calendar days.
func (d Day) AddDays(n int) Day { return Day{d.t.AddDate(0, 0, n)} }

// Monday is the first day of d's week (weeks run Monday to Sunday).
func (d Day) Monday() Day { return d.AddDays(-((int(d.t.Weekday()) + 6) % 7)) }

// Before reports whether d is an earlier day than o.
func (d Day) Before(o Day) bool { return d.t.Before(o.t) }

// After reports whether d is a later day than o.
func (d Day) After(o Day) bool { return d.t.After(o.t) }

// Stored is how the day is saved: 12:00 of the day in loc, in UTC.
func (d Day) Stored(loc *time.Location) time.Time {
	return time.Date(d.t.Year(), d.t.Month(), d.t.Day(), 12, 0, 0, 0, loc).UTC()
}

// daysBetween is the number of days from a to b (negative if b is earlier).
func daysBetween(a, b Day) int { return int(b.t.Sub(a.t).Hours() / 24) }

// dayOfInput is the household-local day a client meant: a bare "YYYY-MM-DD"
// arrives as 00:00 UTC and is that calendar day; any other instant (e.g. the
// 12:00 local the web sends) is its day in loc.
func dayOfInput(t time.Time, loc *time.Location) Day {
	if u := t.UTC(); u.Hour() == 0 && u.Minute() == 0 && u.Second() == 0 && u.Nanosecond() == 0 {
		return NewDay(u.Date())
	}
	return DayIn(t, loc)
}
