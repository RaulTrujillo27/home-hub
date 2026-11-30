package chores

import (
	"testing"
	"time"
)

func mustLoc(t *testing.T, name string) *time.Location {
	t.Helper()
	loc, err := time.LoadLocation(name)
	if err != nil {
		t.Fatal(err)
	}
	return loc
}

func mustTime(t *testing.T, s string) time.Time {
	t.Helper()
	v, err := time.Parse(time.RFC3339, s)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func day(y int, m time.Month, d int) Day { return NewDay(y, m, d) }

// Days are stored as 12:00 of the local day, in UTC.
func TestDayStoredAndBack(t *testing.T) {
	madrid := mustLoc(t, "Europe/Madrid")
	sydney := mustLoc(t, "Australia/Sydney")
	cases := []struct {
		loc  *time.Location
		d    Day
		want string
	}{
		{madrid, day(2026, 3, 28), "2026-03-28T11:00:00Z"}, // CET
		{madrid, day(2026, 3, 29), "2026-03-29T10:00:00Z"}, // CEST (change that night)
		{madrid, day(2026, 10, 25), "2026-10-25T11:00:00Z"},
		{sydney, day(2026, 4, 4), "2026-04-04T01:00:00Z"}, // AEDT
		{sydney, day(2026, 4, 5), "2026-04-05T02:00:00Z"}, // AEST
	}
	for _, c := range cases {
		got := c.d.Stored(c.loc)
		if got.Format(time.RFC3339) != c.want {
			t.Errorf("%s in %s: %s, want %s", c.d, c.loc, got.Format(time.RFC3339), c.want)
		}
		if back := DayIn(got, c.loc); back != c.d {
			t.Errorf("%s in %s: back to %s", c.d, c.loc, back)
		}
	}
	if d, ok := ParseDay("2028-02-29"); !ok || d != day(2028, 2, 29) {
		t.Fatalf("ParseDay leap: %v %v", d, ok)
	}
	for _, bad := range []string{"", "2027-02-29", "2026-13-01", "2026-1-01", "x"} {
		if _, ok := ParseDay(bad); ok {
			t.Errorf("ParseDay(%q) accepted", bad)
		}
	}
}

// NextDue: the next stored due_on after marking the vez due (stored) at the
// instant now (D2), in the household's timezone.
func TestNextDue(t *testing.T) {
	madrid := mustLoc(t, "Europe/Madrid")
	sydney := mustLoc(t, "Australia/Sydney")
	daily := Rule{Repeat: RepeatEveryDays, IntervalDays: 1}
	weekly := Rule{Repeat: RepeatEveryDays, IntervalDays: 7}
	monThu := Rule{Repeat: RepeatWeekdays, Weekdays: []string{"mon", "thu"}}
	mon := Rule{Repeat: RepeatWeekdays, Weekdays: []string{"mon"}}
	m31 := Rule{Repeat: RepeatMonthly, MonthDay: 31}
	m15 := Rule{Repeat: RepeatMonthly, MonthDay: 15}
	cases := []struct {
		name string
		loc  *time.Location
		rule Rule
		due  Day
		now  string
		want Day
	}{
		// Every N days counts from the day it is done.
		{"every 7, done 2 days late", madrid, weekly, day(2026, 11, 30), "2026-12-02T18:00:00Z", day(2026, 12, 9)},
		{"every 7, done 2 days early", madrid, weekly, day(2026, 12, 4), "2026-12-02T18:00:00Z", day(2026, 12, 9)},
		{"every 7, on time", madrid, weekly, day(2026, 12, 2), "2026-12-02T08:00:00Z", day(2026, 12, 9)},
		// Weekdays follow the calendar: first matching day after the vez and today.
		{"mon+thu overdue since mon, done wed", madrid, monThu, day(2026, 11, 30), "2026-12-02T10:00:00Z", day(2026, 12, 3)},
		{"mon+thu, mon done early on sun", madrid, monThu, day(2026, 11, 30), "2026-11-29T10:00:00Z", day(2026, 12, 3)},
		{"mon+thu overdue, done thu: no accumulation", madrid, monThu, day(2026, 11, 30), "2026-12-03T10:00:00Z", day(2026, 12, 7)},
		{"mon only, on time", madrid, mon, day(2026, 11, 30), "2026-11-30T10:00:00Z", day(2026, 12, 7)},
		// Monthly: 29–31 fall on the last day of shorter months.
		{"31 → february (not leap)", madrid, m31, day(2026, 1, 31), "2026-01-31T10:00:00Z", day(2026, 2, 28)},
		{"31 → february (leap)", madrid, m31, day(2028, 1, 31), "2028-01-31T10:00:00Z", day(2028, 2, 29)},
		{"31 after february", madrid, m31, day(2026, 2, 28), "2026-02-28T10:00:00Z", day(2026, 3, 31)},
		{"31 → april", madrid, m31, day(2026, 3, 31), "2026-03-31T10:00:00Z", day(2026, 4, 30)},
		{"31 after april", madrid, m31, day(2026, 4, 30), "2026-04-30T10:00:00Z", day(2026, 5, 31)},
		{"15 overdue a month", madrid, m15, day(2026, 10, 15), "2026-11-20T10:00:00Z", day(2026, 12, 15)},
		{"15 done early", madrid, m15, day(2026, 11, 15), "2026-11-10T10:00:00Z", day(2026, 12, 15)},
		// Midnight and DST in Madrid (March 29 and October 25, 2026).
		{"march: done 23:59 local", madrid, daily, day(2026, 3, 28), "2026-03-28T22:59:00Z", day(2026, 3, 29)},
		{"march: done 00:01 local", madrid, daily, day(2026, 3, 28), "2026-03-28T23:01:00Z", day(2026, 3, 30)},
		{"october: done 23:59 local", madrid, daily, day(2026, 10, 24), "2026-10-24T21:59:00Z", day(2026, 10, 25)},
		{"october: done 00:01 local", madrid, daily, day(2026, 10, 24), "2026-10-24T22:01:00Z", day(2026, 10, 26)},
		{"weekly across march change", madrid, weekly, day(2026, 3, 26), "2026-03-26T12:00:00Z", day(2026, 4, 2)},
		// Another zone (southern hemisphere: DST ends April 5, 2026).
		{"sydney: done 23:59 local", sydney, daily, day(2026, 4, 4), "2026-04-04T12:59:00Z", day(2026, 4, 5)},
		{"sydney: done 00:01 local", sydney, daily, day(2026, 4, 4), "2026-04-04T13:01:00Z", day(2026, 4, 6)},
		{"sydney: monday while UTC is still sunday", sydney, mon, day(2026, 11, 30), "2026-11-29T23:30:00Z", day(2026, 12, 7)},
		{"sydney: 31 → february", sydney, m31, day(2027, 1, 31), "2027-01-31T00:30:00Z", day(2027, 2, 28)},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := NextDue(c.rule, c.due.Stored(c.loc), mustTime(t, c.now), c.loc)
			if want := c.want.Stored(c.loc); !got.Equal(want) {
				t.Fatalf("got %s (%s), want %s (%s)", got.Format(time.RFC3339), DayIn(got, c.loc), want.Format(time.RFC3339), c.want)
			}
		})
	}
}

func TestFirstOnOrAfter(t *testing.T) {
	cases := []struct {
		rule Rule
		from Day
		want Day
	}{
		{Rule{Repeat: RepeatEveryDays, IntervalDays: 3}, day(2026, 12, 2), day(2026, 12, 2)},
		{Rule{Repeat: RepeatWeekdays, Weekdays: []string{"mon", "thu"}}, day(2026, 12, 1), day(2026, 12, 3)},
		{Rule{Repeat: RepeatWeekdays, Weekdays: []string{"tue"}}, day(2026, 12, 1), day(2026, 12, 1)},
		{Rule{Repeat: RepeatWeekdays, Weekdays: []string{"sun"}}, day(2026, 12, 1), day(2026, 12, 6)},
		{Rule{Repeat: RepeatMonthly, MonthDay: 30}, day(2027, 2, 1), day(2027, 2, 28)},
		{Rule{Repeat: RepeatMonthly, MonthDay: 1}, day(2026, 12, 2), day(2027, 1, 1)},
	}
	for _, c := range cases {
		if got := c.rule.FirstOnOrAfter(c.from); got != c.want {
			t.Errorf("%+v from %s: %s, want %s", c.rule, c.from, got, c.want)
		}
	}
}

// Recalculate: changing the repetition moves the pending vez from today.
func TestRecalculate(t *testing.T) {
	today := day(2026, 12, 2) // Wednesday
	every7 := Rule{Repeat: RepeatEveryDays, IntervalDays: 7}
	cases := []struct {
		name    string
		rule    Rule
		current Day
		want    Day
	}{
		{"every N: overdue → today", every7, day(2026, 11, 20), today},
		{"every N: within N days → kept", every7, day(2026, 12, 5), day(2026, 12, 5)},
		{"every N: beyond N days → today+N", every7, day(2026, 12, 20), day(2026, 12, 9)},
		{"weekdays: first matching from today", Rule{Repeat: RepeatWeekdays, Weekdays: []string{"fri"}}, day(2026, 11, 20), day(2026, 12, 4)},
		{"weekdays: today matches", Rule{Repeat: RepeatWeekdays, Weekdays: []string{"wed"}}, day(2026, 12, 20), today},
		{"monthly: first matching from today", Rule{Repeat: RepeatMonthly, MonthDay: 31}, day(2026, 11, 1), day(2026, 12, 31)},
	}
	for _, c := range cases {
		if got := c.rule.Recalculate(c.current, today); got != c.want {
			t.Errorf("%s: %s, want %s", c.name, got, c.want)
		}
	}
}
