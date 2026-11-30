package expenses

import (
	"cmp"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"time"

	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/apis"
	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tools/types"
)

const msgBadPeriod = "El periodo no es válido."

var (
	monthPattern = regexp.MustCompile(`^(\d{4})-(\d{2})$`)
	yearPattern  = regexp.MustCompile(`^\d{4}$`)
)

// Period is a calendar month (Month 1–12) or a whole year (Month 0) in the
// household's timezone.
type Period struct {
	Year  int
	Month int
}

// ResolvePeriod reads the "month" (YYYY-MM) or "year" (YYYY) parameter; with
// neither it is the month of now. Both at once, malformed values or years
// before MinYear are a 400.
func ResolvePeriod(month, year string, now time.Time) (Period, error) {
	switch {
	case month != "" && year != "":
		return Period{}, apis.NewBadRequestError(msgBadPeriod, nil)
	case month != "":
		m := monthPattern.FindStringSubmatch(month)
		if m == nil {
			return Period{}, apis.NewBadRequestError(msgBadPeriod, nil)
		}
		y, errY := strconv.Atoi(m[1])
		mo, errM := strconv.Atoi(m[2])
		if errY != nil || errM != nil || y < MinYear || mo < 1 || mo > 12 {
			return Period{}, apis.NewBadRequestError(msgBadPeriod, nil)
		}
		return Period{Year: y, Month: mo}, nil
	case year != "":
		if !yearPattern.MatchString(year) {
			return Period{}, apis.NewBadRequestError(msgBadPeriod, nil)
		}
		y, err := strconv.Atoi(year)
		if err != nil || y < MinYear {
			return Period{}, apis.NewBadRequestError(msgBadPeriod, nil)
		}
		return Period{Year: y}, nil
	}
	return Period{Year: now.Year(), Month: int(now.Month())}, nil
}

// Bounds returns [start, end) in UTC for the period in loc.
func (p Period) Bounds(loc *time.Location) (time.Time, time.Time) {
	if p.Month == 0 {
		start := time.Date(p.Year, 1, 1, 0, 0, 0, 0, loc)
		return start.UTC(), start.AddDate(1, 0, 0).UTC()
	}
	start := time.Date(p.Year, time.Month(p.Month), 1, 0, 0, 0, 0, loc)
	return start.UTC(), start.AddDate(0, 1, 0).UTC()
}

// Previous is the month or year before.
func (p Period) Previous() Period {
	if p.Month == 0 {
		return Period{Year: p.Year - 1}
	}
	if p.Month == 1 {
		return Period{Year: p.Year - 1, Month: 12}
	}
	return Period{Year: p.Year, Month: p.Month - 1}
}

// String is "YYYY-MM" or "YYYY".
func (p Period) String() string {
	if p.Month == 0 {
		return fmt.Sprintf("%04d", p.Year)
	}
	return fmt.Sprintf("%04d-%02d", p.Year, p.Month)
}

// CategoryTotal, PersonTotal and MonthTotal are report lines; Total is in
// integer cents.
type CategoryTotal struct {
	Category string `json:"category"`
	Name     string `json:"name"`
	Icon     string `json:"icon"`
	Total    int64  `json:"total"`
	Count    int    `json:"count"`
}

type PersonTotal struct {
	User  string `json:"user"`
	Total int64  `json:"total"`
	Count int    `json:"count"`
}

type MonthTotal struct {
	Month string `json:"month"`
	Total int64  `json:"total"`
	Count int    `json:"count"`
}

// Report is the summary of a period (D3 in #8). Total = Σ ByCategory =
// Σ ByPerson + Unassigned (entries without paid_by); for a year, also
// = Σ Months. PreviousTotal is the total of the month or year before.
type Report struct {
	Period        string          `json:"period"` // "month" | "year"
	Month         string          `json:"month,omitempty"`
	Year          int             `json:"year"`
	Currency      string          `json:"currency"`
	Timezone      string          `json:"timezone"`
	Total         int64           `json:"total"`
	Count         int             `json:"count"`
	PreviousTotal int64           `json:"previousTotal"`
	ByCategory    []CategoryTotal `json:"byCategory"`
	ByPerson      []PersonTotal   `json:"byPerson"`
	Unassigned    int64           `json:"unassigned"`
	Months        []MonthTotal    `json:"months,omitempty"`
}

// entry is what the report and the export read of an expense_entries row.
type entry struct {
	date        time.Time
	amount      int64
	category    string
	paidBy      string
	description string
}

// householdContext loads the household's timezone and currency.
func householdContext(app core.App, householdID string) (*time.Location, string, string, error) {
	h, err := app.FindRecordById("households", householdID)
	if err != nil {
		return nil, "", "", err
	}
	tz := h.GetString("timezone")
	loc, err := time.LoadLocation(tz)
	if err != nil {
		return nil, "", "", err
	}
	return loc, tz, h.GetString("currency"), nil
}

// loadEntries returns the household's entries in [start, end), oldest first.
func loadEntries(app core.App, householdID string, start, end time.Time) ([]entry, error) {
	var records []*core.Record
	err := app.RecordQuery(colEntries).
		AndWhere(dbx.HashExp{"household": householdID}).
		AndWhere(dbx.NewExp("[[date]] >= {:start} AND [[date]] < {:end}", dbx.Params{
			"start": start.UTC().Format(types.DefaultDateLayout),
			"end":   end.UTC().Format(types.DefaultDateLayout),
		})).
		OrderBy("date ASC", "id ASC").
		All(&records)
	if err != nil {
		return nil, err
	}
	out := make([]entry, len(records))
	for i, r := range records {
		out[i] = entry{
			date:        r.GetDateTime("date").Time(),
			amount:      int64(r.GetInt("amount")),
			category:    r.GetString("category"),
			paidBy:      r.GetString("paid_by"),
			description: r.GetString("description"),
		}
	}
	return out, nil
}

// BuildReport computes the report of householdID for the "month"/"year"
// parameters (see ResolvePeriod). The caller authorizes.
func BuildReport(app core.App, householdID, month, year string) (*Report, error) {
	loc, tz, currency, err := householdContext(app, householdID)
	if err != nil {
		return nil, err
	}
	p, err := ResolvePeriod(month, year, time.Now().In(loc))
	if err != nil {
		return nil, err
	}
	start, end := p.Bounds(loc)
	entries, err := loadEntries(app, householdID, start, end)
	if err != nil {
		return nil, err
	}
	prevStart, prevEnd := p.Previous().Bounds(loc)
	previous, err := loadEntries(app, householdID, prevStart, prevEnd)
	if err != nil {
		return nil, err
	}
	categories, err := app.FindAllRecords(colCategories, dbx.HashExp{"household": householdID})
	if err != nil {
		return nil, err
	}
	catByID := make(map[string]*core.Record, len(categories))
	for _, c := range categories {
		catByID[c.Id] = c
	}

	r := &Report{Period: "month", Year: p.Year, Currency: currency, Timezone: tz, ByCategory: []CategoryTotal{}, ByPerson: []PersonTotal{}}
	if p.Month == 0 {
		r.Period = "year"
		r.Months = make([]MonthTotal, 12)
		for i := range r.Months {
			r.Months[i].Month = Period{Year: p.Year, Month: i + 1}.String()
		}
	} else {
		r.Month = p.String()
	}
	for _, e := range previous {
		r.PreviousTotal += e.amount
	}
	byCat := map[string]*CategoryTotal{}
	byPerson := map[string]*PersonTotal{}
	for _, e := range entries {
		r.Total += e.amount
		r.Count++
		ct := byCat[e.category]
		if ct == nil {
			ct = &CategoryTotal{Category: e.category}
			if c := catByID[e.category]; c != nil {
				ct.Name, ct.Icon = c.GetString("name"), c.GetString("icon")
			}
			byCat[e.category] = ct
		}
		ct.Total += e.amount
		ct.Count++
		if e.paidBy == "" {
			r.Unassigned += e.amount
		} else {
			pt := byPerson[e.paidBy]
			if pt == nil {
				pt = &PersonTotal{User: e.paidBy}
				byPerson[e.paidBy] = pt
			}
			pt.Total += e.amount
			pt.Count++
		}
		if r.Months != nil {
			m := &r.Months[e.date.In(loc).Month()-1]
			m.Total += e.amount
			m.Count++
		}
	}
	for _, ct := range byCat {
		r.ByCategory = append(r.ByCategory, *ct)
	}
	slices.SortFunc(r.ByCategory, func(a, b CategoryTotal) int {
		return cmp.Or(cmp.Compare(b.Total, a.Total), cmp.Compare(a.Name, b.Name), cmp.Compare(a.Category, b.Category))
	})
	for _, pt := range byPerson {
		r.ByPerson = append(r.ByPerson, *pt)
	}
	slices.SortFunc(r.ByPerson, func(a, b PersonTotal) int {
		return cmp.Or(cmp.Compare(b.Total, a.Total), cmp.Compare(a.User, b.User))
	})
	return r, nil
}
