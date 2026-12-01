package calendar

import (
	"slices"
	"testing"
	"time"
)

func zone(t *testing.T, name string) *time.Location {
	t.Helper()
	l, err := time.LoadLocation(name)
	if err != nil {
		t.Fatal(err)
	}
	return l
}

func mustDay(t *testing.T, s string) Day {
	t.Helper()
	d, ok := ParseDay(s)
	if !ok {
		t.Fatalf("bad day %q", s)
	}
	return d
}

// timed is a series with start/end given as local wall times (unambiguous).
func timed(t *testing.T, l *time.Location, start, end, repeat, until string) Series {
	t.Helper()
	parse := func(s string) time.Time {
		v, err := time.ParseInLocation("2006-01-02 15:04", s, l)
		if err != nil {
			t.Fatal(err)
		}
		return v.UTC()
	}
	s := Series{Start: parse(start), End: parse(end), Repeat: repeat}
	if until != "" {
		s.Until = mustDay(t, until)
	}
	return s
}

// allDay is an all-day series from day start to day end (both included).
func allDay(t *testing.T, l *time.Location, start, end, repeat, until string) Series {
	t.Helper()
	s := Series{AllDay: true, Start: mustDay(t, start).Stored(l), End: mustDay(t, end).Stored(l), Repeat: repeat}
	if until != "" {
		s.Until = mustDay(t, until)
	}
	return s
}

// render: "<key day> <start UTC>/<end UTC> [<first>..<last>]".
func render(spans []Span) []string {
	out := []string{}
	for _, sp := range spans {
		out = append(out, sp.Day.String()+" "+sp.Start.UTC().Format("2006-01-02 15:04")+"/"+sp.End.UTC().Format("2006-01-02 15:04")+
			" ["+sp.First.String()+".."+sp.Last.String()+"]")
	}
	return out
}

func TestSeriesSpans(t *testing.T) {
	madrid, sydney := zone(t, "Europe/Madrid"), zone(t, "Australia/Sydney")
	cases := []struct {
		name     string
		loc      *time.Location
		series   Series
		from, to string
		want     []string
	}{
		{
			"Madrid daily 09:00 across the March change keeps the wall time and 1 h", madrid,
			timed(t, madrid, "2027-03-26 09:00", "2027-03-26 10:00", RepeatDaily, ""), "2027-03-26", "2027-03-29",
			[]string{
				"2027-03-26 2027-03-26 08:00/2027-03-26 09:00 [2027-03-26..2027-03-26]",
				"2027-03-27 2027-03-27 08:00/2027-03-27 09:00 [2027-03-27..2027-03-27]",
				"2027-03-28 2027-03-28 07:00/2027-03-28 08:00 [2027-03-28..2027-03-28]",
				"2027-03-29 2027-03-29 07:00/2027-03-29 08:00 [2027-03-29..2027-03-29]",
			},
		},
		{
			"Madrid weekly 02:30: nonexistent hour in March moves forward by the gap", madrid,
			timed(t, madrid, "2027-03-21 02:30", "2027-03-21 03:00", RepeatWeekly, ""), "2027-03-21", "2027-04-04",
			[]string{
				"2027-03-21 2027-03-21 01:30/2027-03-21 02:00 [2027-03-21..2027-03-21]",
				"2027-03-28 2027-03-28 01:30/2027-03-28 02:00 [2027-03-28..2027-03-28]",
				"2027-04-04 2027-04-04 00:30/2027-04-04 01:00 [2027-04-04..2027-04-04]",
			},
		},
		{
			"Madrid weekly 02:30: ambiguous hour in October takes the first", madrid,
			timed(t, madrid, "2027-10-24 02:30", "2027-10-24 03:00", RepeatWeekly, ""), "2027-10-24", "2027-11-07",
			[]string{
				"2027-10-24 2027-10-24 00:30/2027-10-24 01:00 [2027-10-24..2027-10-24]",
				"2027-10-31 2027-10-31 00:30/2027-10-31 01:00 [2027-10-31..2027-10-31]",
				"2027-11-07 2027-11-07 01:30/2027-11-07 02:00 [2027-11-07..2027-11-07]",
			},
		},
		{
			"Madrid monthly 31: February (not leap), March, April, May", madrid,
			timed(t, madrid, "2027-01-31 10:00", "2027-01-31 11:00", RepeatMonthly, ""), "2027-01-01", "2027-05-31",
			[]string{
				"2027-01-31 2027-01-31 09:00/2027-01-31 10:00 [2027-01-31..2027-01-31]",
				"2027-02-28 2027-02-28 09:00/2027-02-28 10:00 [2027-02-28..2027-02-28]",
				"2027-03-31 2027-03-31 08:00/2027-03-31 09:00 [2027-03-31..2027-03-31]",
				"2027-04-30 2027-04-30 08:00/2027-04-30 09:00 [2027-04-30..2027-04-30]",
				"2027-05-31 2027-05-31 08:00/2027-05-31 09:00 [2027-05-31..2027-05-31]",
			},
		},
		{
			"Madrid monthly 31: leap February", madrid,
			timed(t, madrid, "2028-01-31 10:00", "2028-01-31 11:00", RepeatMonthly, ""), "2028-02-01", "2028-02-29",
			[]string{"2028-02-29 2028-02-29 09:00/2028-02-29 10:00 [2028-02-29..2028-02-29]"},
		},
		{
			"Madrid yearly all-day 29 February", madrid,
			allDay(t, madrid, "2024-02-29", "2024-02-29", RepeatYearly, ""), "2024-01-01", "2028-12-31",
			[]string{
				"2024-02-29 2024-02-29 11:00/2024-02-29 11:00 [2024-02-29..2024-02-29]",
				"2025-02-28 2025-02-28 11:00/2025-02-28 11:00 [2025-02-28..2025-02-28]",
				"2026-02-28 2026-02-28 11:00/2026-02-28 11:00 [2026-02-28..2026-02-28]",
				"2027-02-28 2027-02-28 11:00/2027-02-28 11:00 [2027-02-28..2027-02-28]",
				"2028-02-29 2028-02-29 11:00/2028-02-29 11:00 [2028-02-29..2028-02-29]",
			},
		},
		{
			"Madrid repeat_until is included and ends the series", madrid,
			allDay(t, madrid, "2027-01-01", "2027-01-01", RepeatDaily, "2027-01-03"), "2026-12-30", "2027-01-10",
			[]string{
				"2027-01-01 2027-01-01 11:00/2027-01-01 11:00 [2027-01-01..2027-01-01]",
				"2027-01-02 2027-01-02 11:00/2027-01-02 11:00 [2027-01-02..2027-01-02]",
				"2027-01-03 2027-01-03 11:00/2027-01-03 11:00 [2027-01-03..2027-01-03]",
			},
		},
		{
			"Madrid multi-day all-day weekly event crossing the range start", madrid,
			allDay(t, madrid, "2027-01-03", "2027-01-07", RepeatWeekly, ""), "2027-01-05", "2027-01-11",
			[]string{
				"2027-01-03 2027-01-03 11:00/2027-01-07 11:00 [2027-01-03..2027-01-07]",
				"2027-01-10 2027-01-10 11:00/2027-01-14 11:00 [2027-01-10..2027-01-14]",
			},
		},
		{
			"Madrid timed event crossing midnight into the range", madrid,
			timed(t, madrid, "2027-01-05 22:00", "2027-01-06 02:00", RepeatNone, ""), "2027-01-06", "2027-01-06",
			[]string{"2027-01-05 2027-01-05 21:00/2027-01-06 01:00 [2027-01-05..2027-01-06]"},
		},
		{
			"Madrid timed event ending at midnight does not cover the next day", madrid,
			timed(t, madrid, "2027-01-05 22:00", "2027-01-06 00:00", RepeatNone, ""), "2027-01-06", "2027-01-06",
			[]string{},
		},
		{
			"Madrid single event outside the range", madrid,
			timed(t, madrid, "2027-01-05 10:00", "2027-01-05 11:00", RepeatNone, ""), "2027-01-06", "2027-01-31",
			[]string{},
		},
		{
			"Madrid yearly birthday since 1958", madrid,
			allDay(t, madrid, "1958-05-10", "1958-05-10", RepeatYearly, ""), "2027-05-01", "2027-05-31",
			[]string{"2027-05-10 2027-05-10 10:00/2027-05-10 10:00 [2027-05-10..2027-05-10]"},
		},
		{
			"Madrid daily since 1990", madrid,
			timed(t, madrid, "1990-01-01 09:00", "1990-01-01 09:30", RepeatDaily, ""), "2027-01-01", "2027-01-02",
			[]string{
				"2027-01-01 2027-01-01 08:00/2027-01-01 08:30 [2027-01-01..2027-01-01]",
				"2027-01-02 2027-01-02 08:00/2027-01-02 08:30 [2027-01-02..2027-01-02]",
			},
		},
		{
			"Sydney weekly 02:30: nonexistent hour in October moves forward by the gap", sydney,
			timed(t, sydney, "2027-09-26 02:30", "2027-09-26 03:30", RepeatWeekly, ""), "2027-09-26", "2027-10-10",
			[]string{
				"2027-09-26 2027-09-25 16:30/2027-09-25 17:30 [2027-09-26..2027-09-26]",
				"2027-10-03 2027-10-02 16:30/2027-10-02 17:30 [2027-10-03..2027-10-03]",
				"2027-10-10 2027-10-09 15:30/2027-10-09 16:30 [2027-10-10..2027-10-10]",
			},
		},
		{
			"Sydney weekly 02:30: ambiguous hour in April takes the first", sydney,
			timed(t, sydney, "2027-03-28 02:30", "2027-03-28 03:00", RepeatWeekly, ""), "2027-03-28", "2027-04-11",
			[]string{
				"2027-03-28 2027-03-27 15:30/2027-03-27 16:00 [2027-03-28..2027-03-28]",
				"2027-04-04 2027-04-03 15:30/2027-04-03 16:00 [2027-04-04..2027-04-04]",
				"2027-04-11 2027-04-10 16:30/2027-04-10 17:00 [2027-04-11..2027-04-11]",
			},
		},
		{
			"Sydney daily 09:00 across the October change", sydney,
			timed(t, sydney, "2027-10-02 09:00", "2027-10-02 10:00", RepeatDaily, "2027-10-03"), "2027-10-01", "2027-10-31",
			[]string{
				"2027-10-02 2027-10-01 23:00/2027-10-02 00:00 [2027-10-02..2027-10-02]",
				"2027-10-03 2027-10-02 22:00/2027-10-02 23:00 [2027-10-03..2027-10-03]",
			},
		},
		{
			"Sydney monthly all-day 31: February and April", sydney,
			allDay(t, sydney, "2027-01-31", "2027-01-31", RepeatMonthly, "2027-04-30"), "2027-02-01", "2027-05-31",
			[]string{
				"2027-02-28 2027-02-28 01:00/2027-02-28 01:00 [2027-02-28..2027-02-28]",
				"2027-03-31 2027-03-31 01:00/2027-03-31 01:00 [2027-03-31..2027-03-31]",
				"2027-04-30 2027-04-30 02:00/2027-04-30 02:00 [2027-04-30..2027-04-30]",
			},
		},
		{
			"Sydney yearly 29 February in a leap and a non-leap year", sydney,
			allDay(t, sydney, "2024-02-29", "2024-03-01", RepeatYearly, ""), "2027-02-27", "2028-03-01",
			[]string{
				"2027-02-28 2027-02-28 01:00/2027-03-01 01:00 [2027-02-28..2027-03-01]",
				"2028-02-29 2028-02-29 01:00/2028-03-01 01:00 [2028-02-29..2028-03-01]",
			},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := render(c.series.Spans(c.loc, mustDay(t, c.from), mustDay(t, c.to)))
			if !slices.Equal(got, c.want) {
				t.Fatalf("got\n%q\nwant\n%q", got, c.want)
			}
		})
	}
}

// Expanding a series that started decades ago jumps to the range: the number
// of steps depends on the range, not on the age of the series.
func TestSeriesSpansNotLinear(t *testing.T) {
	madrid := zone(t, "Europe/Madrid")
	from, to := mustDay(t, "2099-01-01"), mustDay(t, "2099-03-03") // 62 days
	for _, c := range []struct {
		series   Series
		maxSteps int
	}{
		{timed(t, madrid, "1900-01-01 09:00", "1900-01-01 10:00", RepeatDaily, ""), 70},
		{timed(t, madrid, "1900-01-01 09:00", "1900-01-01 10:00", RepeatWeekly, ""), 12},
		{allDay(t, madrid, "1900-01-31", "1900-01-31", RepeatMonthly, ""), 5},
		{allDay(t, madrid, "1900-02-28", "1900-03-28", RepeatMonthly, ""), 6},
		{allDay(t, madrid, "1904-02-29", "1904-02-29", RepeatYearly, ""), 3},
	} {
		spans, steps := c.series.spans(madrid, from, to)
		if len(spans) == 0 || steps > c.maxSteps {
			t.Fatalf("%s: %d spans in %d steps (max %d)", c.series.Repeat, len(spans), steps, c.maxSteps)
		}
	}
}

func TestSeriesIsOccurrence(t *testing.T) {
	madrid := zone(t, "Europe/Madrid")
	weekly := timed(t, madrid, "2027-01-05 18:00", "2027-01-05 19:00", RepeatWeekly, "2027-02-02")
	monthly := allDay(t, madrid, "2027-01-31", "2027-01-31", RepeatMonthly, "")
	yearly := allDay(t, madrid, "2024-02-29", "2024-02-29", RepeatYearly, "")
	daily := allDay(t, madrid, "2027-01-05", "2027-01-05", RepeatDaily, "")
	once := timed(t, madrid, "2027-01-05 18:00", "2027-01-05 19:00", RepeatNone, "")
	for _, c := range []struct {
		s    Series
		day  string
		want bool
	}{
		{weekly, "2027-01-05", true}, {weekly, "2027-01-12", true}, {weekly, "2027-01-13", false},
		{weekly, "2026-12-29", false}, {weekly, "2027-02-02", true}, {weekly, "2027-02-09", false},
		{monthly, "2027-02-28", true}, {monthly, "2027-02-27", false}, {monthly, "2027-04-30", true}, {monthly, "2027-05-30", false},
		{yearly, "2027-02-28", true}, {yearly, "2028-02-28", false}, {yearly, "2028-02-29", true}, {yearly, "2027-03-01", false},
		{daily, "2030-06-01", true}, {daily, "2027-01-04", false},
		{once, "2027-01-05", true}, {once, "2027-01-12", false},
	} {
		if got := c.s.IsOccurrence(madrid, mustDay(t, c.day)); got != c.want {
			t.Errorf("%s %s: %v, want %v", c.s.Repeat, c.day, got, c.want)
		}
	}
}

func TestWallTime(t *testing.T) {
	madrid, sydney := zone(t, "Europe/Madrid"), zone(t, "Australia/Sydney")
	for _, c := range []struct {
		loc  *time.Location
		day  string
		h, m int
		want string
	}{
		{madrid, "2027-03-28", 2, 30, "2027-03-28 01:30"}, // gap: 03:30 CEST
		{madrid, "2027-10-31", 2, 30, "2027-10-31 00:30"}, // ambiguous: the first (CEST)
		{madrid, "2027-10-31", 3, 0, "2027-10-31 02:00"},  // after the overlap
		{madrid, "2027-07-01", 0, 0, "2027-06-30 22:00"},  // plain
		{sydney, "2027-10-03", 2, 0, "2027-10-02 16:00"},  // gap start: 03:00 AEDT
		{sydney, "2027-04-04", 2, 0, "2027-04-03 15:00"},  // ambiguous: the first (AEDT)
		{sydney, "2027-04-04", 2, 59, "2027-04-03 15:59"}, // ambiguous: the first (AEDT)
	} {
		if got := wallTime(c.loc, mustDay(t, c.day), c.h, c.m, 0, 0).UTC().Format("2006-01-02 15:04"); got != c.want {
			t.Errorf("%s %s %02d:%02d: %s, want %s", c.loc, c.day, c.h, c.m, got, c.want)
		}
	}
}

// An unknown repetition (never saved: the hooks reject it) yields only the
// first occurrence and always terminates.
func TestSeriesUnknownRepeatTerminates(t *testing.T) {
	madrid := zone(t, "Europe/Madrid")
	s := timed(t, madrid, "2027-01-05 18:00", "2027-01-05 19:00", "hourly", "")
	done := make(chan []Span, 1)
	go func() { done <- s.Spans(madrid, mustDay(t, "2027-01-01"), mustDay(t, "2027-03-01")) }()
	select {
	case got := <-done:
		if len(got) != 1 || got[0].Day.String() != "2027-01-05" {
			t.Fatalf("spans: %q", render(got))
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Spans did not terminate")
	}
	if s.IsOccurrence(madrid, mustDay(t, "2027-01-06")) {
		t.Fatal("unknown repetition matched another day")
	}
}
