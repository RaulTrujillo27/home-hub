package chores

import (
	"slices"
	"time"
)

// Day is a calendar day of the household (a civil date, no time nor zone).
// It is saved in due_on as 12:00 of that day in the household's timezone,
// converted to UTC (like the dates of expenses): noon never changes day with
// a DST change.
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

// Weekday of the day.
func (d Day) Weekday() time.Weekday { return d.t.Weekday() }

// Before reports whether d is an earlier day than o.
func (d Day) Before(o Day) bool { return d.t.Before(o.t) }

// After reports whether d is a later day than o.
func (d Day) After(o Day) bool { return d.t.After(o.t) }

// IsZero reports whether d is the zero Day.
func (d Day) IsZero() bool { return d.t.IsZero() }

// Stored is how the day is saved: 12:00 of the day in loc, in UTC.
func (d Day) Stored(loc *time.Location) time.Time {
	return time.Date(d.t.Year(), d.t.Month(), d.t.Day(), 12, 0, 0, 0, loc).UTC()
}

// daysBetween is the number of days from a to b (negative if b is earlier).
func daysBetween(a, b Day) int { return int(b.t.Sub(a.t).Hours() / 24) }

func maxDay(a, b Day) Day {
	if a.After(b) {
		return a
	}
	return b
}

// Repetition types (D1).
const (
	RepeatEveryDays = "every_days"
	RepeatWeekdays  = "weekdays"
	RepeatMonthly   = "monthly"
	// RepeatOnce is "once" (#151): with an optional due day (#173), never
	// rescheduled; marking it done leaves it inactive (done) until undone.
	RepeatOnce = "once"
)

// Weekday ids of the weekdays field, Monday first.
var weekdayIDs = []string{"mon", "tue", "wed", "thu", "fri", "sat", "sun"}

func weekdayID(w time.Weekday) string { return weekdayIDs[(int(w)+6)%7] }

// Rule is how a task repeats (D1): every IntervalDays days, on some Weekdays,
// or monthly on MonthDay (29–31 fall on the last day of shorter months).
type Rule struct {
	Repeat       string
	IntervalDays int
	Weekdays     []string
	MonthDay     int
}

// matches reports whether d is a day of a calendar rule (weekdays, monthly).
func (r Rule) matches(d Day) bool {
	switch r.Repeat {
	case RepeatWeekdays:
		return slices.Contains(r.Weekdays, weekdayID(d.Weekday()))
	case RepeatMonthly:
		last := NewDay(d.t.Year(), d.t.Month()+1, 0).t.Day()
		return d.t.Day() == min(r.MonthDay, last)
	}
	return false
}

// maxSearch bounds the search of a calendar rule (a monthly rule always
// matches within two months; an invalid rule never does).
const maxSearch = 62

// FirstOnOrAfter is the first day of the rule from d (d itself for every N
// days). An invalid calendar rule returns d.
func (r Rule) FirstOnOrAfter(d Day) Day {
	if r.Repeat == RepeatEveryDays {
		return d
	}
	for i := 0; i <= maxSearch; i++ {
		if c := d.AddDays(i); r.matches(c) {
			return c
		}
	}
	return d
}

// Next is the vez after due when it is marked (done or skipped) on doneOn (D2):
// every N days counts from doneOn; weekdays and monthly follow the calendar:
// the first matching day after both due and doneOn. Overdue veces never
// accumulate (D3): only one vez is ever pending.
func (r Rule) Next(due, doneOn Day) Day {
	if r.Repeat == RepeatEveryDays {
		return doneOn.AddDays(max(r.IntervalDays, 1))
	}
	return r.FirstOnOrAfter(maxDay(due, doneOn).AddDays(1))
}

// Recalculate is the pending vez after the repetition changes, from today:
// weekdays and monthly, the first matching day from today; every N days, the
// current vez kept within [today, today+N].
func (r Rule) Recalculate(current, today Day) Day {
	if r.Repeat != RepeatEveryDays {
		return r.FirstOnOrAfter(today)
	}
	if limit := today.AddDays(max(r.IntervalDays, 1)); current.After(limit) {
		return limit
	}
	return maxDay(current, today)
}

// NextDue is the stored due_on after marking the vez stored in due at the
// instant now, in the household's timezone loc.
func NextDue(r Rule, due, now time.Time, loc *time.Location) time.Time {
	return r.Next(DayIn(due, loc), DayIn(now, loc)).Stored(loc)
}
