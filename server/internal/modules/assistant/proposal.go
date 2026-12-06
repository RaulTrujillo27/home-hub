package assistant

import (
	"slices"
	"time"

	"github.com/raultrujillo27/home-hub/server/internal/modules/calendar"
	"github.com/raultrujillo27/home-hub/server/internal/modules/chores"
	"github.com/raultrujillo27/home-hub/server/internal/modules/shopping"
)

// Household is what the assistant knows of the active household while it
// builds a proposal: only its own data.
type Household struct {
	Location *time.Location
	// ActorID is the member who writes ("yo", "me").
	ActorID string
	Members []Member
	// Lists are the shopping lists (none if shopping is not enabled).
	Lists []List
	// Modules are the target modules (shopping, calendar, chores) enabled
	// in the household.
	Modules map[string]bool
}

// Card is one resolved proposal, ready to paint and edit, and what confirm
// receives back (docs/modules/assistant.md). Absent fields are empty.
//
//   - shopping: Name, Quantity (0 = none), Unit, List (list id, "" = the
//     default list).
//   - event: Title, Day ("YYYY-MM-DD", household-local; "" = ask the day),
//     Time ("HH:MM" local; "" = all day, D6), Repeat (calendar: none,
//     daily, weekly, monthly, yearly), People (user ids; none = everyone).
//   - chore: Title, Repeat (chores: once, dated by FirstDay or undated, every_days with
//     IntervalDays, weekdays with Weekdays "mon".."sun", monthly with
//     MonthDay), FirstDay ("YYYY-MM-DD"; "" = today for repeating, undated for once),
//     People (user ids: fixed to them; none = anyone).
//
// AskWho (proposals only) means the text named someone who is not a member
// or is ambiguous: the card asks "¿Quién?" (CA-4).
type Card struct {
	Kind string `json:"kind"`

	Name     string  `json:"name,omitempty"`
	Quantity float64 `json:"quantity,omitempty"`
	Unit     string  `json:"unit,omitempty"`
	List     string  `json:"list,omitempty"`

	Title  string `json:"title,omitempty"`
	Day    string `json:"day,omitempty"`
	Time   string `json:"time,omitempty"`
	Repeat string `json:"repeat,omitempty"`

	IntervalDays int      `json:"interval_days,omitempty"`
	Weekdays     []string `json:"weekdays,omitempty"`
	MonthDay     int      `json:"month_day,omitempty"`
	FirstDay     string   `json:"first_day,omitempty"`

	People []string `json:"people,omitempty"`
	AskWho bool     `json:"ask_who,omitempty"`
}

// Unclear is a part of the text the assistant does not propose, with why.
type Unclear struct {
	Text   string `json:"text"`
	Reason string `json:"reason"`
}

// Proposal is the answer of propose. Message is set when there is nothing
// to propose.
type Proposal struct {
	Items         []Card    `json:"items"`
	NotUnderstood []Unclear `json:"not_understood"`
	Message       string    `json:"message,omitempty"`
}

// Messages of a proposal.
const (
	MsgNothing       = "No he entendido nada que apuntar"
	reasonUnclear    = "No sé qué hacer con esto."
	reasonTooMany    = "Solo puedo proponer 20 cosas a la vez."
	reasonNoShopping = "La lista de la compra no está activada en esta casa."
	reasonNoCalendar = "El calendario no está activado en esta casa."
	reasonNoChores   = "Las tareas no están activadas en esta casa."
	reasonWeeks      = "No sé repetir una tarea en varios días cada varias semanas; añádela a mano."
	reasonMonths     = "No sé repetir una tarea cada varios meses; añádela a mano."
	reasonYears      = "Las tareas no se pueden repetir cada año; añádela a mano."
)

// BuildProposal turns the model answer into resolved cards: strict
// validation, the phase 0 normalizations, the said-time rule, dates in the
// household's timezone from now, people and lists of the household, and
// only the target modules enabled there (CA-2). Pure: it saves nothing and
// text is only read in memory. It never fails: what is not valid goes to
// NotUnderstood with a reason.
func BuildProposal(content, text string, h Household, now time.Time) Proposal {
	p := Proposal{Items: []Card{}, NotUnderstood: []Unclear{}}
	out, err := parseOutput(content)
	if err != nil {
		p.Message = MsgNothing
		return p
	}
	unclear := func(label, reason string) {
		p.NotUnderstood = append(p.NotUnderstood, Unclear{Text: label, Reason: reason})
	}
	seen := map[string]bool{}
	var items []rawItem
	for i, data := range out.Items {
		if i >= MaxItems {
			unclear("", reasonTooMany)
			break
		}
		it, label, reason := parseItem(data)
		if reason != "" {
			unclear(label, reason)
			continue
		}
		normalize(it, text)
		k := it.key()
		if seen[k] {
			continue
		}
		seen[k] = true
		items = append(items, it)
	}
	loc := h.Location
	if loc == nil {
		loc = time.UTC
	}
	today := todayIn(now, loc)
	for _, it := range items {
		var cards []Card
		var label, reason string
		switch {
		case it.Shopping != nil:
			label = it.Shopping.Name
			if !h.Modules[shopping.ID] {
				reason = reasonNoShopping
				break
			}
			cards = []Card{h.shoppingCard(it.Shopping)}
		case it.Event != nil:
			label = it.Event.Title
			if !h.Modules[calendar.ID] {
				reason = reasonNoCalendar
				break
			}
			cards = h.eventCards(it.Event, text, now.In(loc), today)
		default:
			label = it.Chore.Title
			if !h.Modules[chores.ID] {
				reason = reasonNoChores
				break
			}
			var c Card
			c, reason = h.choreCard(it.Chore, today)
			cards = []Card{c}
		}
		if reason != "" {
			unclear(label, reason)
			continue
		}
		p.Items = append(p.Items, cards...)
	}
	for _, s := range checkUnclear(out.NotUnderstood) {
		unclear(s, reasonUnclear)
	}
	if len(p.Items) > MaxItems {
		p.Items = p.Items[:MaxItems]
		unclear("", reasonTooMany)
	}
	if len(p.Items) == 0 {
		p.Message = MsgNothing
	}
	return p
}

// normalize applies the phase 0 rules to a chore: a day that is really a
// repetition becomes the repetition (if it had none) and is dropped.
func normalize(it rawItem, text string) {
	c := it.Chore
	if c == nil || c.When == nil || c.When.Day == nil {
		return
	}
	rep := repeatFromDay(*c.When.Day, text)
	if rep == nil {
		return
	}
	if c.Repeat == nil {
		c.Repeat = rep
	}
	c.When.Day = nil
	if c.When.Time == nil {
		c.When = nil
	}
}

func (h Household) shoppingCard(s *rawShopping) Card {
	c := Card{Kind: KindShopping, Name: s.Name}
	if s.Quantity != nil {
		c.Quantity = *s.Quantity
	}
	if s.Unit != nil {
		c.Unit = *s.Unit
	}
	if s.List != nil {
		c.List = resolveList(*s.List, h.Lists)
	}
	return c
}

// people resolves the names of an item: ids (no duplicates) and whether
// someone could not be resolved.
func (h Household) people(names []string) ([]string, bool) {
	var ids []string
	ask := false
	for _, n := range names {
		id, res := resolvePerson(n, h.Members, h.ActorID)
		switch res {
		case personFound:
			if !slices.Contains(ids, id) {
				ids = append(ids, id)
			}
		case personUnknown:
			ask = true
		}
	}
	return ids, ask
}

// eventCards resolves an event: one card, or one per weekday when the day
// is a weekly repetition ("los martes y jueves").
func (h Household) eventCards(e *rawEvent, text string, now, today time.Time) []Card {
	c := Card{Kind: KindEvent, Title: e.Title, Repeat: calendar.RepeatNone}
	c.People, c.AskWho = h.people(e.People)
	var dayExpr string
	if e.When != nil {
		if e.When.Time != nil {
			c.Time = saidTime(*e.When.Time, text)
		}
		if e.When.Day != nil {
			dayExpr = *e.When.Day
		}
	}
	if dayExpr == "" {
		if c.Time != "" {
			// A time without a day: today, or tomorrow if it already passed.
			d := today
			if c.Time <= clock(now.Hour(), now.Minute()) {
				d = today.AddDate(0, 0, 1)
			}
			c.Day = dayString(d)
		}
		return []Card{c}
	}
	if rep := repeatFromDay(dayExpr, text); rep != nil {
		if rep.Every == "day" {
			c.Day, c.Repeat = dayString(today), calendar.RepeatDaily
			return []Card{c}
		}
		var cards []Card
		for _, name := range rep.Weekdays {
			wc := c
			wc.People = slices.Clone(c.People)
			wc.Day, wc.Repeat = dayString(onOrAfter(today, weekdayWords[fold(name)])), calendar.RepeatWeekly
			cards = append(cards, wc)
		}
		return cards
	}
	if d, ok := resolveDay(dayExpr, today); ok {
		c.Day = dayString(d)
	}
	return []Card{c}
}

// onOrAfter is the first wd from today (today included).
func onOrAfter(today time.Time, wd time.Weekday) time.Time {
	return today.AddDate(0, 0, (int(wd)-int(today.Weekday())+7)%7)
}

// choreCard resolves a chore. Chores have no time. A chore without a
// repetition is once: dated with the said day (first_day), undated without
// one or when the day is beyond chores.MaxFirstDays.
func (h Household) choreCard(t *rawChore, today time.Time) (Card, string) {
	c := Card{Kind: KindChore, Title: t.Title, Repeat: chores.RepeatOnce}
	c.People, c.AskWho = h.people(t.People)
	var first time.Time
	if t.When != nil && t.When.Day != nil {
		if d, ok := resolveDay(*t.When.Day, today); ok && !d.After(today.AddDate(0, 0, chores.MaxFirstDays)) {
			first = d
		}
	}
	r := t.Repeat
	if r == nil {
		// A single chore with a said day is dated (once + first day, today
		// included); a day out of the chores range is left undated.
		if !first.IsZero() {
			c.FirstDay = dayString(first)
		}
		return c, ""
	}
	n := 1
	if r.Interval != nil {
		n = *r.Interval
	}
	var wds []time.Weekday
	for _, name := range r.Weekdays {
		wd := weekdayWords[fold(name)]
		if !slices.Contains(wds, wd) {
			wds = append(wds, wd)
		}
	}
	slices.SortFunc(wds, func(a, b time.Weekday) int { return isoWeekday(a) - isoWeekday(b) })
	from := today
	if !first.IsZero() {
		from = first
	}
	switch r.Every {
	case "day":
		c.Repeat, c.IntervalDays = chores.RepeatEveryDays, n
	case "week":
		switch {
		case len(wds) > 0 && n == 1:
			c.Repeat = chores.RepeatWeekdays
			for _, wd := range wds {
				c.Weekdays = append(c.Weekdays, weekdayIDs[wd])
			}
		case len(wds) == 0:
			c.Repeat, c.IntervalDays = chores.RepeatEveryDays, 7*n
		case len(wds) == 1:
			c.Repeat, c.IntervalDays = chores.RepeatEveryDays, 7*n
			first = onOrAfter(from, wds[0])
		default:
			return c, reasonWeeks
		}
	case "month":
		if n != 1 {
			return c, reasonMonths
		}
		c.Repeat, c.MonthDay = chores.RepeatMonthly, from.Day()
	default:
		return c, reasonYears
	}
	if !first.IsZero() && first.After(today) {
		c.FirstDay = dayString(first)
	}
	return c, ""
}
