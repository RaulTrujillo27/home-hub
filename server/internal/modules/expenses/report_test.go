package expenses_test

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/pocketbase/pocketbase/core"

	"github.com/raultrujillo27/home-hub/server/internal/core/coretest"
)

type reportLine struct {
	Category string `json:"category"`
	Name     string `json:"name"`
	Icon     string `json:"icon"`
	User     string `json:"user"`
	Month    string `json:"month"`
	Total    int64  `json:"total"`
	Count    int    `json:"count"`
}

type report struct {
	Period        string       `json:"period"`
	Month         string       `json:"month"`
	Year          int          `json:"year"`
	Currency      string       `json:"currency"`
	Timezone      string       `json:"timezone"`
	Total         int64        `json:"total"`
	Count         int          `json:"count"`
	PreviousTotal int64        `json:"previousTotal"`
	ByCategory    []reportLine `json:"byCategory"`
	ByPerson      []reportLine `json:"byPerson"`
	Unassigned    int64        `json:"unassigned"`
	Months        []reportLine `json:"months"`
}

func (a *api) report(house, user, query string) report {
	a.t.Helper()
	status, body := a.do(http.MethodGet, routeURL(house, "/report"+query), user, nil)
	if status != http.StatusOK {
		a.t.Fatalf("report %s: %d %s", query, status, body)
	}
	var r report
	a.mustJSON(body, &r)
	return r
}

// checkSums: total = Σ categories = Σ persons + unassigned (and = Σ months
// for a year).
func checkSums(t *testing.T, r report) {
	t.Helper()
	var cats, persons, months int64
	count := 0
	for _, l := range r.ByCategory {
		cats += l.Total
		count += l.Count
	}
	for _, l := range r.ByPerson {
		persons += l.Total
	}
	for _, l := range r.Months {
		months += l.Total
	}
	if cats != r.Total || persons+r.Unassigned != r.Total || count != r.Count {
		t.Fatalf("sums: total %d, categories %d, persons %d + unassigned %d, count %d vs %d", r.Total, cats, persons, r.Unassigned, count, r.Count)
	}
	if r.Period == "year" && months != r.Total {
		t.Fatalf("sums: total %d, months %d", r.Total, months)
	}
}

func TestReportMonth(t *testing.T) {
	w := expensesWorld(t, true)
	a := newAPI(t, w)

	r := a.report(coretest.HouseA, coretest.Carol, "?month=2026-11")
	checkSums(t, r)
	if r.Period != "month" || r.Month != "2026-11" || r.Currency != "EUR" || r.Timezone != "Europe/Madrid" {
		t.Fatalf("header: %+v", r)
	}
	if r.Total != 5720 || r.Count != 2 || r.PreviousTotal != 305 || r.Unassigned != 0 {
		t.Fatalf("totals: %+v", r)
	}
	// Categories by total, highest first; persons too.
	if len(r.ByCategory) != 2 || r.ByCategory[0].Category != catSuperA || r.ByCategory[0].Name != "Supermercado" || r.ByCategory[0].Icon != "🛒" ||
		r.ByCategory[0].Total != 4520 || r.ByCategory[1].Category != catOcioA || r.ByCategory[1].Total != 1200 {
		t.Fatalf("byCategory: %+v", r.ByCategory)
	}
	if len(r.ByPerson) != 2 || r.ByPerson[0].User != coretest.Alice || r.ByPerson[0].Total != 4520 || r.ByPerson[1].User != coretest.Carol || r.ByPerson[1].Total != 1200 {
		t.Fatalf("byPerson: %+v", r.ByPerson)
	}

	r = a.report(coretest.HouseA, coretest.Alice, "?month=2026-10")
	checkSums(t, r)
	if r.Total != 305 || r.Unassigned != 305 || len(r.ByPerson) != 0 || r.PreviousTotal != 0 {
		t.Fatalf("october: %+v", r)
	}

	// Empty month: zeros and empty lists, never null.
	status, body := a.do(http.MethodGet, routeURL(coretest.HouseA, "/report?month=2025-01"), coretest.Alice, nil)
	if status != 200 || !strings.Contains(body, `"byCategory":[]`) || !strings.Contains(body, `"byPerson":[]`) || !strings.Contains(body, `"total":0`) {
		t.Fatalf("empty month: %d %s", status, body)
	}

	// Without parameters: the current month in the household's timezone.
	madrid, err := time.LoadLocation("Europe/Madrid")
	if err != nil {
		t.Fatal(err)
	}
	if r := a.report(coretest.HouseA, coretest.Alice, ""); r.Period != "month" || r.Month != time.Now().In(madrid).Format("2006-01") {
		t.Fatalf("default period: %+v", r)
	}
}

// Months are computed in the household's timezone (Europe/Madrid), across
// both daylight saving changes.
func TestReportMonthBoundaries(t *testing.T) {
	w := coretest.NewWorld(t, func(app core.App) error {
		enable(t, app, map[string]bool{coretest.HouseA: true})
		coretest.Save(t, app, "expense_categories", catOtrosA, map[string]any{"household": coretest.HouseA, "name": "Otros", "is_default": true})
		for _, e := range []struct {
			date   string
			amount int64
		}{
			{"2025-12-31 23:30:00.000Z", 1},     // 2026-01-01 00:30 CET → January 2026
			{"2026-03-29 01:30:00.000Z", 10},    // 03:30 CEST, the night of the change → March
			{"2026-03-31 21:30:00.000Z", 100},   // 23:30 CEST on 31 March → March
			{"2026-03-31 22:30:00.000Z", 1000},  // 00:30 CEST on 1 April → April
			{"2026-10-25 00:30:00.000Z", 2000},  // 02:30 CEST, the night of the change back → October
			{"2026-10-31 22:30:00.000Z", 20000}, // 23:30 CET on 31 October → October
			{"2026-10-31 23:00:00.000Z", 40000}, // 00:00 CET on 1 November → November
			{"2026-11-30 22:59:59.000Z", 80000}, // 23:59:59 CET on 30 November → November
			{"2026-11-30 23:00:00.000Z", 3},     // 00:00 CET on 1 December → December
		} {
			coretest.Save(t, app, "expense_entries", "", map[string]any{
				"household": coretest.HouseA, "category": catOtrosA, "description": "Borde", "date": e.date, "amount": e.amount,
				"created_by": coretest.Alice, "updated_by": coretest.Alice,
			})
		}
		return nil
	})
	w.Register = register
	a := newAPI(t, w)

	for month, want := range map[string]int64{
		"2025-12": 0, "2026-01": 1, "2026-02": 0, "2026-03": 110, "2026-04": 1000,
		"2026-10": 22000, "2026-11": 120000, "2026-12": 3,
	} {
		r := a.report(coretest.HouseA, coretest.Alice, "?month="+month)
		checkSums(t, r)
		if r.Total != want {
			t.Errorf("%s: total %d, want %d", month, r.Total, want)
		}
	}
	r := a.report(coretest.HouseA, coretest.Alice, "?month=2026-11")
	if r.PreviousTotal != 22000 {
		t.Fatalf("previous of November = %d, want 22000", r.PreviousTotal)
	}

	y := a.report(coretest.HouseA, coretest.Alice, "?year=2026")
	checkSums(t, y)
	if y.Period != "year" || y.Year != 2026 || y.Total != 1+110+1000+22000+120000+3 || len(y.Months) != 12 {
		t.Fatalf("year: %+v", y)
	}
	wantMonths := []int64{1, 0, 110, 1000, 0, 0, 0, 0, 0, 22000, 120000, 3}
	for i, m := range y.Months {
		if m.Total != wantMonths[i] || m.Month != time.Date(2026, time.Month(i+1), 1, 0, 0, 0, 0, time.UTC).Format("2006-01") {
			t.Fatalf("month %d: %+v, want %d", i+1, m, wantMonths[i])
		}
	}
	if y.Unassigned != y.Total || len(y.ByCategory) != 1 || y.ByCategory[0].Total != y.Total {
		t.Fatalf("year breakdown: %+v", y)
	}
	if prev := a.report(coretest.HouseA, coretest.Alice, "?year=2025"); prev.Total != 0 || y.PreviousTotal != 0 {
		t.Fatalf("2025 total %d, previous of 2026 %d", prev.Total, y.PreviousTotal)
	}
}

func TestReportBadPeriod(t *testing.T) {
	w := expensesWorld(t, true)
	a := newAPI(t, w)
	for _, q := range []string{"?month=2026-13", "?month=2026-1", "?month=abc", "?month=1999-12", "?year=1999", "?year=20266", "?year=x", "?month=2026-11&year=2026"} {
		for _, path := range []string{"/report", "/export.csv"} {
			status, body := a.do(http.MethodGet, routeURL(coretest.HouseA, path+q), coretest.Alice, nil)
			if status != 400 || !strings.Contains(body, "El periodo no es válido") {
				t.Errorf("%s%s: %d %s", path, q, status, body)
			}
		}
	}
}

func TestExportCSV(t *testing.T) {
	w := expensesWorld(t, true)
	a := newAPI(t, w)
	// Carol has a nickname in A; Alice only her account name.
	m, err := a.app.FindRecordById("memberships", coretest.MembershipCarolA)
	if err != nil {
		t.Fatal(err)
	}
	m.Set("nickname", "Caro")
	if err := a.app.Save(m); err != nil {
		t.Fatal(err)
	}
	for _, e := range []map[string]any{
		{"description": "=HYPERLINK(\"x\")", "amount": 1, "date": "2026-12-01 11:00:00.000Z"},
		{"description": "+34 600", "amount": 99999999, "date": "2026-12-02 11:00:00.000Z"},
		{"description": "-5; menos", "amount": 10, "date": "2026-12-03 11:00:00.000Z", "paid_by": coretest.Carol},
		{"description": "@user", "amount": 100, "date": "2026-12-04 11:00:00.000Z"},
	} {
		if status, body := a.do(http.MethodPost, entriesURL, coretest.Alice, newEntry(e)); status != 200 {
			t.Fatalf("create %v: %d %s", e, status, body)
		}
	}

	status, header, body := a.doRaw(http.MethodGet, routeURL(coretest.HouseA, "/export.csv?year=2026"), coretest.Alice, nil)
	if status != 200 {
		t.Fatalf("export: %d %s", status, body)
	}
	if ct := header.Get("Content-Type"); ct != "text/csv; charset=utf-8" {
		t.Fatalf("content-type %q", ct)
	}
	if cd := header.Get("Content-Disposition"); cd != `attachment; filename="gastos-2026.csv"` {
		t.Fatalf("content-disposition %q", cd)
	}
	want := "\xef\xbb\xbf" + strings.Join([]string{
		"Fecha;Descripción;Categoría;Pagado por;Importe",
		"05/10/2026;Pan;Supermercado;Sin indicar;3,05",
		"10/11/2026;Mercadona;Supermercado;" + coretest.Alice + ";45,20",
		"20/11/2026;Cine;Ocio;Caro;12,00",
		`01/12/2026;"'=HYPERLINK(""x"")";Supermercado;Sin indicar;0,01`,
		"02/12/2026;'+34 600;Supermercado;Sin indicar;999999,99",
		`03/12/2026;"'-5; menos";Supermercado;Caro;0,10`,
		"04/12/2026;'@user;Supermercado;Sin indicar;1,00",
	}, "\r\n") + "\r\n"
	if body != want {
		t.Fatalf("csv:\n%q\nwant:\n%q", body, want)
	}

	// Month export; a payer who left the house shows as a former member.
	if err := a.app.Delete(m); err != nil {
		t.Fatal(err)
	}
	status, header, body = a.doRaw(http.MethodGet, routeURL(coretest.HouseA, "/export.csv?month=2026-11"), coretest.Alice, nil)
	if status != 200 || header.Get("Content-Disposition") != `attachment; filename="gastos-2026-11.csv"` ||
		!strings.Contains(body, "20/11/2026;Cine;Ocio;Antiguo miembro;12,00\r\n") || strings.Contains(body, "Pan") {
		t.Fatalf("month export: %d %q %s", status, header.Get("Content-Disposition"), body)
	}
}
