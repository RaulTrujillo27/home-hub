package calendar

import (
	"time"
)

// Repetition types (spec §1).
const (
	RepeatNone    = "none"
	RepeatDaily   = "daily"
	RepeatWeekly  = "weekly"
	RepeatMonthly = "monthly"
	RepeatYearly  = "yearly"
)

var repeatValues = []string{RepeatNone, RepeatDaily, RepeatWeekly, RepeatMonthly, RepeatYearly}

// Series is the time of an event: a single occurrence (RepeatNone) or a
// series repeating daily, weekly (same weekday), monthly (same day of the
// month, or the last day when the month is shorter) or yearly (same day and
// month; 29 February → 28 in common years), until Until (included; zero =
// forever). Each occurrence is identified by its original household-local
// start day.
//
// Timed occurrences keep the local wall time of Start and the real duration
// End-Start; all-day ones keep their number of days (Start and End are 12:00
// local of the first and last day).
type Series struct {
	AllDay     bool
	Start, End time.Time
	Repeat     string
	Until      Day
}

// Span is one occurrence: Day is its key (original local start day), Start
// and End its instants, First and Last the local days it covers.
type Span struct {
	Day         Day
	Start, End  time.Time
	First, Last Day
}

// repeats reports whether the series has a known repetition.
func (s Series) repeats() bool {
	switch s.Repeat {
	case RepeatDaily, RepeatWeekly, RepeatMonthly, RepeatYearly:
		return true
	}
	return false
}

// first is the key day of the first occurrence.
func (s Series) first(loc *time.Location) Day { return DayIn(s.Start, loc) }

// dayAt is the key day of occurrence k (k ≥ 0) from the first day d0.
func (s Series) dayAt(d0 Day, k int) Day {
	switch s.Repeat {
	case RepeatDaily:
		return d0.AddDays(k)
	case RepeatWeekly:
		return d0.AddDays(7 * k)
	case RepeatMonthly:
		y, m, dd := d0.Date()
		return clampedDay(y, m+time.Month(k), dd)
	case RepeatYearly:
		y, m, dd := d0.Date()
		return clampedDay(y+k, m, dd)
	}
	return d0 // none: only k = 0
}

// startIndex is an index k whose day is not after lo (or 0), computed without
// walking the earlier occurrences.
func (s Series) startIndex(d0, lo Day) int {
	if !lo.After(d0) {
		return 0
	}
	var k int
	switch s.Repeat {
	case RepeatDaily:
		k = daysBetween(d0, lo)
	case RepeatWeekly:
		k = daysBetween(d0, lo) / 7
	case RepeatMonthly:
		k = monthsBetween(d0, lo) - 1
	case RepeatYearly:
		y0, _, _ := d0.Date()
		y, _, _ := lo.Date()
		k = y - y0 - 1
	}
	return max(k, 0)
}

// maxSpanDays bounds the number of local days an occurrence covers after its
// key day (all-day: exact; timed: the duration rounded up, plus DST slack).
func (s Series) maxSpanDays(loc *time.Location) int {
	if s.AllDay {
		return daysBetween(DayIn(s.Start, loc), DayIn(s.End, loc))
	}
	return int(s.End.Sub(s.Start)/(24*time.Hour)) + 2
}

// At is the occurrence whose key is day d (d must be an occurrence).
func (s Series) At(loc *time.Location, d Day) Span {
	d0 := s.first(loc)
	if s.AllDay {
		n := daysBetween(d0, DayIn(s.End, loc))
		last := d.AddDays(n)
		return Span{Day: d, Start: d.Stored(loc), End: last.Stored(loc), First: d, Last: last}
	}
	start := s.Start.UTC()
	if d != d0 {
		lt := s.Start.In(loc)
		start = wallTime(loc, d, lt.Hour(), lt.Minute(), lt.Second(), lt.Nanosecond())
	}
	end := start.Add(s.End.Sub(s.Start))
	return Span{Day: d, Start: start, End: end, First: DayIn(start, loc), Last: lastDayOf(start, end, loc)}
}

// IsOccurrence reports whether d is the key day of an occurrence.
func (s Series) IsOccurrence(loc *time.Location, d Day) bool {
	d0 := s.first(loc)
	if d.Before(d0) || (!s.Until.IsZero() && d.After(s.Until)) {
		return false
	}
	var k int
	switch s.Repeat {
	case RepeatDaily:
		return true
	case RepeatWeekly:
		return daysBetween(d0, d)%7 == 0
	case RepeatMonthly:
		k = monthsBetween(d0, d)
	case RepeatYearly:
		y0, _, _ := d0.Date()
		y, _, _ := d.Date()
		k = y - y0
	default:
		return d == d0
	}
	return s.dayAt(d0, k) == d
}

// Spans lists, in order, the occurrences that cover some day of [from, to]
// in loc. The cost depends on the range, not on how old the series is.
func (s Series) Spans(loc *time.Location, from, to Day) []Span {
	spans, _ := s.spans(loc, from, to)
	return spans
}

// spans is Spans plus the number of occurrence days computed (for tests).
func (s Series) spans(loc *time.Location, from, to Day) ([]Span, int) {
	out := []Span{}
	d0 := s.first(loc)
	lo := from.AddDays(-s.maxSpanDays(loc))
	steps := 0
	for k := s.startIndex(d0, lo); ; k++ {
		// Without a known repetition there is only the first occurrence
		// (unknown values never reach the database: the hooks reject them).
		if k > 0 && !s.repeats() {
			break
		}
		d := s.dayAt(d0, k)
		steps++
		if d.After(to) || (!s.Until.IsZero() && d.After(s.Until)) {
			break
		}
		if d.Before(lo) {
			continue
		}
		sp := s.At(loc, d)
		if sp.Last.Before(from) || sp.First.After(to) {
			continue
		}
		out = append(out, sp)
	}
	return out, steps
}
