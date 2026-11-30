package expenses_test

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/pocketbase/dbx"

	"github.com/raultrujillo27/home-hub/server/internal/core/coretest"
)

func TestEntryAmountValidation(t *testing.T) {
	w := expensesWorld(t, true)
	a := newAPI(t, w)
	cases := []struct {
		name   string
		amount any
		status int
		msg    string
	}{
		{"zero", 0, 400, "El importe debe ser mayor que 0"},
		{"negative", -100, 400, "El importe debe ser mayor que 0"},
		{"decimal", 12.5, 400, "El importe debe ser un número entero de céntimos"},
		{"over max", 100000000, 400, "El importe no puede superar 999.999,99"},
		{"missing", nil, 400, "El importe debe ser mayor que 0"},
		{"one cent", 1, 200, `"amount":1`},
		{"max", 99999999, 200, `"amount":99999999`},
	}
	for _, c := range cases {
		body := newEntry(map[string]any{"amount": c.amount})
		if c.amount == nil {
			delete(body, "amount")
		}
		status, out := a.do(http.MethodPost, entriesURL, coretest.Alice, body)
		if status != c.status || !strings.Contains(out, c.msg) {
			t.Errorf("%s: %d %s, want %d %q", c.name, status, out, c.status, c.msg)
		}
	}
	// Same checks on update.
	status, out := a.do(http.MethodPatch, entriesURL+"/"+entryA1, coretest.Carol, map[string]any{"amount": 0})
	if status != 400 || !strings.Contains(out, "El importe debe ser mayor que 0") {
		t.Fatalf("update amount 0: %d %s", status, out)
	}
	if got := a.record("expense_entries", entryA1).GetInt("amount"); got != 4520 {
		t.Fatalf("amount changed to %d", got)
	}
}

func TestEntryFieldValidation(t *testing.T) {
	w := expensesWorld(t, true)
	a := newAPI(t, w)
	now := time.Now().UTC()
	cases := []struct {
		name   string
		fields map[string]any
		status int
		msg    string
	}{
		{"empty description", map[string]any{"description": "   "}, 400, "La descripción es obligatoria"},
		{"long description", map[string]any{"description": strings.Repeat("a", 121)}, 400, "La descripción no puede superar 120 caracteres"},
		{"120 runes", map[string]any{"description": strings.Repeat("ñ", 120)}, 200, `"description":"ñ`},
		{"no category", map[string]any{"category": ""}, 400, "Elige una categoría"},
		{"missing category", map[string]any{"category": "catmissing00000"}, 400, "La categoría no existe"},
		{"no date", map[string]any{"date": ""}, 400, "La fecha es obligatoria"},
		{"before 2000", map[string]any{"date": "1999-12-31 12:00:00.000Z"}, 400, "La fecha debe estar entre el año 2000 y dentro de un año"},
		{"too far", map[string]any{"date": now.AddDate(1, 0, 2).Format("2006-01-02 15:04:05.000Z")}, 400, "La fecha debe estar entre el año 2000 y dentro de un año"},
		{"next month", map[string]any{"date": now.AddDate(0, 1, 0).Format("2006-01-02 15:04:05.000Z")}, 200, `"id":"`},
		{"trimmed", map[string]any{"description": "  Luz  "}, 200, `"description":"Luz"`},
	}
	for _, c := range cases {
		status, out := a.do(http.MethodPost, entriesURL, coretest.Alice, newEntry(c.fields))
		if status != c.status || !strings.Contains(out, c.msg) {
			t.Errorf("%s: %d %s, want %d %q", c.name, status, out, c.status, c.msg)
		}
	}
}

// A category of another house or a paid_by who is not a member is rejected,
// on create and on update.
func TestEntryCrossHouseReferences(t *testing.T) {
	w := expensesWorld(t, true)
	a := newAPI(t, w)

	status, out := a.do(http.MethodPost, entriesURL, coretest.Alice, newEntry(map[string]any{"category": catSuperB}))
	if status != 400 || !strings.Contains(out, "La categoría no existe") {
		t.Fatalf("create with B's category: %d %s", status, out)
	}
	status, out = a.do(http.MethodPatch, entriesURL+"/"+entryA1, coretest.Alice, map[string]any{"category": catSuperB})
	if status != 400 || !strings.Contains(out, "La categoría no existe") {
		t.Fatalf("update with B's category: %d %s", status, out)
	}
	for _, paidBy := range []string{coretest.Bob, coretest.Admin, "usermissing0000"} {
		status, out = a.do(http.MethodPost, entriesURL, coretest.Alice, newEntry(map[string]any{"paid_by": paidBy}))
		if status != 400 || !strings.Contains(out, "La persona que pagó debe ser miembro de la casa") {
			t.Fatalf("create paid_by %s: %d %s", paidBy, status, out)
		}
	}
	status, out = a.do(http.MethodPatch, entriesURL+"/"+entryA1, coretest.Alice, map[string]any{"paid_by": coretest.Bob})
	if status != 400 || !strings.Contains(out, "La persona que pagó debe ser miembro de la casa") {
		t.Fatalf("update paid_by Bob: %d %s", status, out)
	}
	if r := a.record("expense_entries", entryA1); r.GetString("category") != catSuperA || r.GetString("paid_by") != coretest.Alice {
		t.Fatal("entry A1 changed")
	}
	// Valid: Carol (member of A) and "not indicated".
	for _, paidBy := range []string{coretest.Carol, ""} {
		status, out = a.do(http.MethodPost, entriesURL, coretest.Alice, newEntry(map[string]any{"paid_by": paidBy}))
		if status != 200 || !strings.Contains(out, `"paid_by":"`+paidBy+`"`) {
			t.Fatalf("create paid_by %q: %d %s", paidBy, status, out)
		}
	}
	// Moving an entry to another house where the caller is also a member
	// (Carol: A and C) is refused too.
	enable(t, a.app, map[string]bool{coretest.HouseC: true})
	status, _ = a.do(http.MethodPatch, entriesURL+"/"+entryA2, coretest.Carol, map[string]any{"household": coretest.HouseC})
	if status != 404 || a.record("expense_entries", entryA2).GetString("household") != coretest.HouseA {
		t.Fatalf("move A2 to C: %d", status)
	}
}

// A payer who later leaves the house does not block editing other fields.
func TestEntryFormerPayerKeepsEditable(t *testing.T) {
	w := expensesWorld(t, true)
	a := newAPI(t, w)
	m, err := a.app.FindRecordById("memberships", coretest.MembershipCarolA)
	if err != nil {
		t.Fatal(err)
	}
	if err := a.app.Delete(m); err != nil {
		t.Fatal(err)
	}
	status, out := a.do(http.MethodPatch, entriesURL+"/"+entryA2, coretest.Alice, map[string]any{"amount": 1300})
	if status != 200 || !strings.Contains(out, `"paid_by":"`+coretest.Carol+`"`) {
		t.Fatalf("edit entry paid by a former member: %d %s", status, out)
	}
}

// Any member edits and deletes an entry created by another; created_by is
// set by the server and cannot be forged or changed; updated_by shows who
// edited it last.
func TestEntryAuthorship(t *testing.T) {
	w := expensesWorld(t, true)
	a := newAPI(t, w)

	status, out := a.do(http.MethodPost, entriesURL, coretest.Carol, newEntry(map[string]any{"created_by": coretest.Alice, "updated_by": coretest.Alice}))
	if status != 200 {
		t.Fatalf("create: %d %s", status, out)
	}
	var created struct{ ID string }
	a.mustJSON(out, &created)
	r := a.record("expense_entries", created.ID)
	if r.GetString("created_by") != coretest.Carol || r.GetString("updated_by") != coretest.Carol {
		t.Fatalf("created_by/updated_by = %s/%s, want Carol", r.GetString("created_by"), r.GetString("updated_by"))
	}

	// Alice edits Carol's entry and tries to rewrite created_by.
	status, out = a.do(http.MethodPatch, entriesURL+"/"+created.ID, coretest.Alice, map[string]any{"description": "Lidl", "created_by": coretest.Alice, "updated_by": coretest.Carol})
	if status != 200 {
		t.Fatalf("update by another member: %d %s", status, out)
	}
	r = a.record("expense_entries", created.ID)
	if r.GetString("description") != "Lidl" || r.GetString("created_by") != coretest.Carol || r.GetString("updated_by") != coretest.Alice {
		t.Fatalf("after update: description %q created_by %s updated_by %s", r.GetString("description"), r.GetString("created_by"), r.GetString("updated_by"))
	}

	// Carol deletes an entry created by Alice.
	if status, out := a.do(http.MethodDelete, entriesURL+"/"+entryA1, coretest.Carol, nil); status != 204 {
		t.Fatalf("delete by another member: %d %s", status, out)
	}
	if a.record("expense_entries", entryA1) != nil {
		t.Fatal("entry A1 still exists")
	}
}

// Creating an entry records one activity event, without amount or
// description; editing and deleting record none (D10).
func TestEntryActivity(t *testing.T) {
	w := expensesWorld(t, true)
	a := newAPI(t, w)
	before := a.count("activity", nil)

	status, out := a.do(http.MethodPost, entriesURL, coretest.Carol, newEntry(map[string]any{"description": "Mercadona centro", "amount": 4321}))
	if status != 200 {
		t.Fatalf("create: %d %s", status, out)
	}
	var created struct{ ID string }
	a.mustJSON(out, &created)
	events, err := a.app.FindAllRecords("activity", dbx.HashExp{"module_id": "expenses"})
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != 1 {
		t.Fatalf("events = %d, want 1", len(events))
	}
	e := events[0]
	if e.GetString("household") != coretest.HouseA || e.GetString("actor") != coretest.Carol || e.GetString("action") != "expense_created" ||
		e.GetString("ref_collection") != "expense_entries" || e.GetString("ref_id") != created.ID {
		t.Fatalf("event = %v", e.PublicExport())
	}
	summary := e.GetString("summary")
	if summary != "Ha añadido un gasto en Supermercado" || strings.Contains(summary, "43") || strings.Contains(summary, "Mercadona") {
		t.Fatalf("summary = %q", summary)
	}

	a.do(http.MethodPatch, entriesURL+"/"+created.ID, coretest.Alice, map[string]any{"amount": 1})
	a.do(http.MethodDelete, entriesURL+"/"+created.ID, coretest.Alice, nil)
	if n := a.count("activity", nil); n != before+1 {
		t.Fatalf("activity events = %d, want %d", n, before+1)
	}
}
