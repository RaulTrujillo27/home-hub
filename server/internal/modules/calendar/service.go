package calendar

import (
	"cmp"
	"fmt"
	"slices"
	"time"

	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/apis"
	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tools/types"
)

const msgEventNotFound = "El evento no existe."

// editableFields are the fields a "solo este" edit may change.
var editableFields = []string{"title", "all_day", "start", "end", "members", "location", "notes", "color", "reminder"}

// Occurrence is one appearance of an event in the calendar: Day is its key
// (original local start day of the series), Days the local days it covers.
// Notes are not included (has_notes only): the detail reads the event.
type Occurrence struct {
	Event     string   `json:"event"`
	Day       string   `json:"day"`
	Start     string   `json:"start"`
	End       string   `json:"end"`
	AllDay    bool     `json:"all_day"`
	Title     string   `json:"title"`
	Color     string   `json:"color"`
	Members   []string `json:"members"`
	Location  string   `json:"location"`
	HasNotes  bool     `json:"has_notes"`
	Reminder  string   `json:"reminder"`
	Recurring bool     `json:"recurring"`
	Exception string   `json:"exception"`
	Days      []string `json:"days"`

	start       time.Time
	first, last Day
	// updated is the last change of the series or of the edited occurrence.
	updated time.Time
}

// OccurrenceList is the answer of GET …/occurrences.
type OccurrenceList struct {
	From      string       `json:"from"`
	To        string       `json:"to"`
	Today     string       `json:"today"`
	Timezone  string       `json:"timezone"`
	Truncated bool         `json:"truncated"`
	Items     []Occurrence `json:"items"`
}

// Occurrences lists the household's occurrences that cover some day of
// [from, to] ("YYYY-MM-DD", both included, 1–MaxRangeDays days, from within
// MaxRangeYears of today), sorted by first day, all-day first, start, title
// and event; at most MaxOccurrences (Truncated). The caller authorizes.
func Occurrences(app core.App, householdID, from, to string, now time.Time) (*OccurrenceList, error) {
	loc, err := householdLocation(app, householdID)
	if err != nil {
		return nil, err
	}
	today := DayIn(now, loc)
	bad := apis.NewBadRequestError("El periodo no es válido.", nil)
	start, ok := ParseDay(from)
	if !ok {
		return nil, bad
	}
	end, ok := ParseDay(to)
	if !ok {
		return nil, bad
	}
	if start.Before(today.AddYears(-MaxRangeYears)) || start.After(today.AddYears(MaxRangeYears)) {
		return nil, bad
	}
	if end.Before(start) || end.After(start.AddDays(MaxRangeDays-1)) {
		return nil, apis.NewBadRequestError(fmt.Sprintf("El periodo debe ser de 1 a %d días.", MaxRangeDays), nil)
	}
	items, truncated, err := expand(app, householdID, loc, start, end, MaxOccurrences)
	if err != nil {
		return nil, err
	}
	return &OccurrenceList{
		From: start.String(), To: end.String(), Today: today.String(), Timezone: loc.String(),
		Truncated: truncated, Items: items,
	}, nil
}

// UpcomingItem is an occurrence with who should be reminded: the people
// involved who are still members or, if there are none, the whole household.
type UpcomingItem struct {
	Occurrence
	Recipients []string `json:"recipients"`
}

// Upcoming lists the household's occurrences that start in [from, to) (at
// most MaxRangeDays apart), with their reminder and recipients, for the
// reminders of E8. All-day occurrences start at 12:00 local of their first
// day. The caller authorizes.
func Upcoming(app core.App, householdID string, from, to time.Time) ([]UpcomingItem, error) {
	if to.Before(from) || to.Sub(from) > MaxRangeDays*24*time.Hour {
		return nil, fmt.Errorf("calendar: invalid upcoming range %s – %s", from, to)
	}
	loc, err := householdLocation(app, householdID)
	if err != nil {
		return nil, err
	}
	items, _, err := expand(app, householdID, loc, DayIn(from, loc), DayIn(to, loc), 0)
	if err != nil {
		return nil, err
	}
	members, err := memberIDs(app, householdID)
	if err != nil {
		return nil, err
	}
	slices.Sort(members)
	out := []UpcomingItem{}
	for _, it := range items {
		if it.start.Before(from) || !it.start.Before(to) {
			continue
		}
		recipients := []string{}
		for _, u := range it.Members {
			if slices.Contains(members, u) {
				recipients = append(recipients, u)
			}
		}
		if len(recipients) == 0 {
			recipients = slices.Clone(members)
		}
		out = append(out, UpcomingItem{Occurrence: it, Recipients: recipients})
	}
	slices.SortStableFunc(out, func(a, b UpcomingItem) int { return a.start.Compare(b.start) })
	return out, nil
}

// expand builds the occurrences covering [from, to]: the series (minus the
// days with an exception) plus the modified exceptions that fall in the range,
// even if their original day does not. limit > 0 keeps only the first limit
// (truncated = true when there were more).
func expand(app core.App, householdID string, loc *time.Location, from, to Day, limit int) ([]Occurrence, bool, error) {
	lo, hi := from.Midnight(loc), to.AddDays(1).Midnight(loc)
	slack := -(MaxDurationDays + 2)
	var events []*core.Record
	err := app.RecordQuery(colEvents).
		AndWhere(dbx.HashExp{"household": householdID}).
		AndWhere(dbx.NewExp("[[start]] < {:hi}", dbx.Params{"hi": stamp(hi)})).
		AndWhere(dbx.NewExp("([[repeat]] != {:none} OR [[end]] >= {:lo})", dbx.Params{"none": RepeatNone, "lo": stamp(lo)})).
		AndWhere(dbx.NewExp("(COALESCE([[repeat_until]], '') = '' OR [[repeat_until]] >= {:ulo})", dbx.Params{"ulo": stamp(lo.AddDate(0, 0, slack))})).
		All(&events)
	if err != nil {
		return nil, false, err
	}
	// Days of the series that have an exception (cancelled or modified).
	var exceptions []*core.Record
	err = app.RecordQuery(colExceptions).
		AndWhere(dbx.HashExp{"household": householdID}).
		AndWhere(dbx.Between("occurrence_day", from.AddDays(slack).String(), to.String())).
		All(&exceptions)
	if err != nil {
		return nil, false, err
	}
	excepted := make(map[string]bool, len(exceptions))
	for _, ex := range exceptions {
		excepted[ex.GetString("event")+"|"+ex.GetString("occurrence_day")] = true
	}
	// Modified occurrences in the range, wherever their original day is.
	var modified []*core.Record
	err = app.RecordQuery(colExceptions).
		AndWhere(dbx.HashExp{"household": householdID, "kind": KindModified}).
		AndWhere(dbx.NewExp("[[start]] < {:hi} AND [[end]] >= {:lo}", dbx.Params{"hi": stamp(hi), "lo": stamp(lo)})).
		All(&modified)
	if err != nil {
		return nil, false, err
	}

	items := []Occurrence{}
	truncated := false
	add := func(o Occurrence) {
		items = append(items, o)
		// Bound the memory of pathological ranges: keep only the first ones.
		if limit > 0 && len(items) >= 4*limit {
			sortOccurrences(items)
			items, truncated = items[:limit], true
		}
	}
	for _, ev := range events {
		s := seriesOf(ev, loc)
		recurring := s.Repeat != RepeatNone
		for _, sp := range s.Spans(loc, from, to) {
			if recurring && excepted[ev.Id+"|"+sp.Day.String()] {
				continue
			}
			add(occurrenceOf(ev, ev.Id, sp, recurring, ""))
		}
	}
	for _, ex := range modified {
		sp := exceptionSpan(ex, loc)
		if sp.Last.Before(from) || sp.First.After(to) {
			continue
		}
		add(occurrenceOf(ex, ex.GetString("event"), sp, true, ex.Id))
	}
	sortOccurrences(items)
	if limit > 0 && len(items) > limit {
		items, truncated = items[:limit], true
	}
	for i := range items {
		it := &items[i]
		it.Days = []string{}
		for d := it.first; !d.After(it.last); d = d.AddDays(1) {
			it.Days = append(it.Days, d.String())
		}
	}
	return items, truncated, nil
}

func sortOccurrences(items []Occurrence) {
	slices.SortFunc(items, func(a, b Occurrence) int {
		allDay := func(o Occurrence) int {
			if o.AllDay {
				return 0
			}
			return 1
		}
		return cmp.Or(
			cmp.Compare(a.first.String(), b.first.String()),
			cmp.Compare(allDay(a), allDay(b)),
			a.start.Compare(b.start),
			cmp.Compare(a.Title, b.Title),
			cmp.Compare(a.Event, b.Event),
			cmp.Compare(a.Day, b.Day),
		)
	})
}

// seriesOf reads the time of an event.
func seriesOf(ev *core.Record, loc *time.Location) Series {
	s := Series{
		AllDay: ev.GetBool("all_day"),
		Start:  ev.GetDateTime("start").Time(),
		End:    ev.GetDateTime("end").Time(),
		Repeat: ev.GetString("repeat"),
	}
	if u := ev.GetDateTime("repeat_until"); !u.IsZero() && s.Repeat != RepeatNone {
		s.Until = DayIn(u.Time(), loc)
	}
	return s
}

// exceptionSpan is the time of a modified exception.
func exceptionSpan(ex *core.Record, loc *time.Location) Span {
	start, end := ex.GetDateTime("start").Time(), ex.GetDateTime("end").Time()
	day, _ := ParseDay(ex.GetString("occurrence_day"))
	sp := Span{Day: day, Start: start, End: end, First: DayIn(start, loc)}
	if ex.GetBool("all_day") {
		sp.Last = DayIn(end, loc)
	} else {
		sp.Last = lastDayOf(start, end, loc)
	}
	return sp
}

// occurrenceOf builds an occurrence from the fields of r (event or modified
// exception) and its span.
func occurrenceOf(r *core.Record, event string, sp Span, recurring bool, exception string) Occurrence {
	members := r.GetStringSlice("members")
	if members == nil {
		members = []string{}
	}
	return Occurrence{
		Event: event, Day: sp.Day.String(), Start: stamp(sp.Start), End: stamp(sp.End),
		AllDay: r.GetBool("all_day"), Title: r.GetString("title"), Color: r.GetString("color"),
		Members: members, Location: r.GetString("location"), HasNotes: r.GetString("notes") != "",
		Reminder: r.GetString("reminder"), Recurring: recurring, Exception: exception,
		start: sp.Start, first: sp.First, last: sp.Last, updated: r.GetDateTime("updated").Time(),
	}
}

// stamp formats an instant like PocketBase stores dates.
func stamp(t time.Time) string { return t.UTC().Format(types.DefaultDateLayout) }

// EditOccurrence ("solo este") saves the fields of one occurrence of a
// series (the key day) as a modified exception: a copy of the occurrence the
// first time, then the fields sent on top (only editableFields). The caller
// authorizes.
func EditOccurrence(app core.App, householdID, eventID, day string, fields map[string]any, actorID string, now time.Time) (*core.Record, error) {
	var out *core.Record
	err := app.RunInTransaction(func(tx core.App) error {
		t, err := findOccurrence(tx, householdID, eventID, day, now)
		if err != nil {
			return err
		}
		ex := t.exception
		if ex != nil && ex.GetString("kind") == KindCancelled {
			return apis.NewNotFoundError("Ese día del evento se ha borrado.", nil)
		}
		if ex == nil {
			if ex, err = newException(tx, t, KindModified); err != nil {
				return err
			}
			sp := seriesOf(t.event, t.loc).At(t.loc, t.day)
			for _, f := range editableFields {
				ex.Set(f, t.event.Get(f))
			}
			ex.Set("start", sp.Start)
			ex.Set("end", sp.End)
		}
		for _, f := range editableFields {
			if v, ok := fields[f]; ok {
				ex.Set(f, v)
			}
		}
		ex.Set("updated_by", actorID)
		if err := tx.Save(ex); err != nil {
			return err
		}
		out = ex
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// CancelOccurrence ("solo este") deletes one occurrence of a series: a
// cancelled exception (a modified one becomes cancelled). Deleting it again
// changes nothing. The caller authorizes.
func CancelOccurrence(app core.App, householdID, eventID, day, actorID string, now time.Time) error {
	return app.RunInTransaction(func(tx core.App) error {
		t, err := findOccurrence(tx, householdID, eventID, day, now)
		if err != nil {
			return err
		}
		ex := t.exception
		switch {
		case ex == nil:
			if ex, err = newException(tx, t, KindCancelled); err != nil {
				return err
			}
		case ex.GetString("kind") == KindCancelled:
			return nil
		default:
			ex.Set("kind", KindCancelled)
		}
		ex.Set("updated_by", actorID)
		return tx.Save(ex)
	})
}

// target is an occurrence of a series and its exception, if any.
type target struct {
	event     *core.Record
	loc       *time.Location
	day       Day
	exception *core.Record
}

// findOccurrence loads, inside tx, the event of the household (404
// otherwise) and checks that day is one of its occurrences (400 otherwise).
func findOccurrence(tx core.App, householdID, eventID, day string, now time.Time) (*target, error) {
	loc, err := householdLocation(tx, householdID)
	if err != nil {
		return nil, err
	}
	ev, err := findInHousehold(tx, colEvents, householdID, eventID)
	if err != nil {
		return nil, err
	}
	if ev == nil {
		return nil, apis.NewNotFoundError(msgEventNotFound, nil)
	}
	d, ok := ParseDay(day)
	today := DayIn(now, loc)
	if !ok || d.Before(today.AddYears(-MaxRangeYears)) || d.After(today.AddYears(MaxRangeYears)) {
		return nil, apis.NewBadRequestError("El día no es válido.", nil)
	}
	s := seriesOf(ev, loc)
	if s.Repeat == RepeatNone {
		return nil, apis.NewBadRequestError("Este evento no se repite.", nil)
	}
	if !s.IsOccurrence(loc, d) {
		return nil, apis.NewBadRequestError("Ese día no es una aparición del evento.", nil)
	}
	var rows []*core.Record
	err = tx.RecordQuery(colExceptions).
		AndWhere(dbx.HashExp{"event": ev.Id, "occurrence_day": d.String()}).
		Limit(1).
		All(&rows)
	if err != nil {
		return nil, err
	}
	t := &target{event: ev, loc: loc, day: d}
	if len(rows) > 0 {
		t.exception = rows[0]
	}
	return t, nil
}

// newException starts an exception of the target, within MaxExceptions.
func newException(tx core.App, t *target, kind string) (*core.Record, error) {
	n, err := tx.CountRecords(colExceptions, dbx.HashExp{"event": t.event.Id})
	if err != nil {
		return nil, err
	}
	if n >= MaxExceptions {
		return nil, apis.NewBadRequestError(fmt.Sprintf("Este evento ya tiene el máximo de %d días cambiados o borrados.", MaxExceptions), nil)
	}
	c, err := tx.FindCachedCollectionByNameOrId(colExceptions)
	if err != nil {
		return nil, err
	}
	ex := core.NewRecord(c)
	ex.Load(map[string]any{
		"household":      t.event.GetString("household"),
		"event":          t.event.Id,
		"occurrence_day": t.day.String(),
		"kind":           kind,
	})
	return ex, nil
}
