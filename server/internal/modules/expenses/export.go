package expenses

import (
	"bytes"
	"encoding/csv"
	"fmt"
	"strings"
	"time"

	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"
)

// bom (U+FEFF, as UTF-8 bytes) lets spreadsheets detect the encoding.
const bom = "\xef\xbb\xbf"

// Payer labels in the export.
const (
	payerUnassigned = "Sin indicar"
	payerFormer     = "Antiguo miembro"
	payerUnnamed    = "Miembro"
)

// Export is the CSV of a period (D4 in #8) for a spreadsheet in Spanish:
// UTF-8 with BOM, ";" separator, CRLF, dates DD/MM/YYYY in the household's
// timezone and amounts with a decimal comma computed from integer cents.
// Text cells are escaped against formula injection (safeCell).
func Export(app core.App, householdID, month, year string) (filename string, data []byte, err error) {
	loc, _, _, err := householdContext(app, householdID)
	if err != nil {
		return "", nil, err
	}
	p, err := ResolvePeriod(month, year, time.Now().In(loc))
	if err != nil {
		return "", nil, err
	}
	start, end := p.Bounds(loc)
	entries, err := loadEntries(app, householdID, start, end)
	if err != nil {
		return "", nil, err
	}
	categories, err := app.FindAllRecords(colCategories, dbx.HashExp{"household": householdID})
	if err != nil {
		return "", nil, err
	}
	catNames := make(map[string]string, len(categories))
	for _, c := range categories {
		catNames[c.Id] = c.GetString("name")
	}
	payers, err := payerNames(app, householdID)
	if err != nil {
		return "", nil, err
	}

	var buf bytes.Buffer
	buf.WriteString(bom) // spreadsheets detect UTF-8
	w := csv.NewWriter(&buf)
	w.Comma = ';'
	w.UseCRLF = true
	if err := w.Write([]string{"Fecha", "Descripción", "Categoría", "Pagado por", "Importe"}); err != nil {
		return "", nil, err
	}
	for _, e := range entries {
		payer := payerUnassigned
		if e.paidBy != "" {
			payer = payerFormer
			if name, ok := payers[e.paidBy]; ok {
				payer = name
			}
		}
		row := []string{
			e.date.In(loc).Format("02/01/2006"),
			safeCell(e.description),
			safeCell(catNames[e.category]),
			safeCell(payer),
			formatCents(e.amount),
		}
		if err := w.Write(row); err != nil {
			return "", nil, err
		}
	}
	w.Flush()
	if err := w.Error(); err != nil {
		return "", nil, err
	}
	return "gastos-" + p.String() + ".csv", buf.Bytes(), nil
}

// payerNames maps each current member of the household to the name the
// household sees: the per-household nickname, else the account name. Never
// the email.
func payerNames(app core.App, householdID string) (map[string]string, error) {
	memberships, err := app.FindAllRecords("memberships", dbx.HashExp{"household": householdID})
	if err != nil {
		return nil, err
	}
	out := make(map[string]string, len(memberships))
	for _, m := range memberships {
		name := strings.TrimSpace(m.GetString("nickname"))
		if name == "" {
			u, err := app.FindRecordById("users", m.GetString("user"))
			if err != nil {
				return nil, err
			}
			name = strings.TrimSpace(u.GetString("name"))
		}
		if name == "" {
			name = payerUnnamed
		}
		out[m.GetString("user")] = name
	}
	return out, nil
}

// formatCents renders integer cents with a decimal comma and no thousands
// separator ("1234,56"), without floating point.
func formatCents(cents int64) string {
	sign := ""
	u := uint64(cents)
	if cents < 0 {
		sign = "-"
		u = -u // two's complement: also right for math.MinInt64
	}
	return fmt.Sprintf("%s%d,%02d", sign, u/100, u%100)
}

// safeCell prefixes a quote to text that a spreadsheet would run as a
// formula (=, +, -, @, tab or carriage return first; OWASP CSV injection).
func safeCell(s string) string {
	if s != "" && strings.ContainsRune("=+-@\t\r", rune(s[0])) {
		return "'" + s
	}
	return s
}
