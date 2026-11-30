package meals_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/pocketbase/dbx"

	"github.com/raultrujillo27/home-hub/server/internal/core/coretest"
)

func newEntry(fields map[string]any) map[string]any {
	data := map[string]any{"household": coretest.HouseA, "day": "2026-11-30", "slot": "lunch"}
	for k, v := range fields {
		data[k] = v
	}
	return data
}

// createEntry posts an entry and returns its id.
func createEntry(t *testing.T, a *api, user string, fields map[string]any) string {
	t.Helper()
	status, body := a.do(http.MethodPost, entriesURL, user, newEntry(fields))
	if status != 200 {
		t.Fatalf("create entry %v: %d %s", fields, status, body)
	}
	var rec struct{ ID string }
	a.mustJSON(body, &rec)
	return rec.ID
}

// A dish is a recipe of the same house or a free text; the day is the
// household-local day (12:00 local in UTC); positions are assigned in order,
// up to 4 per meal; servings default to the recipe's.
func TestMenuEntryCreate(t *testing.T) {
	w := mealsWorld(t, true)
	a := newAPI(t, w)
	first := createEntry(t, a, coretest.Carol, map[string]any{"recipe": recipeLentejasA, "text": "ignorado", "created_by": coretest.Bob})
	r := a.record("meals_menu_entries", first)
	if r.GetString("created_by") != coretest.Carol || r.GetString("updated_by") != coretest.Carol {
		t.Fatalf("authorship = %s/%s", r.GetString("created_by"), r.GetString("updated_by"))
	}
	if got := r.GetDateTime("day").String(); got != "2026-11-30 11:00:00.000Z" {
		t.Fatalf("day stored as %s", got)
	}
	if r.GetInt("servings") != 4 || r.GetString("text") != "" || r.GetInt("position") != 0 {
		t.Fatalf("entry = servings %d, text %q, position %d", r.GetInt("servings"), r.GetString("text"), r.GetInt("position"))
	}
	// An instant (what the web may send) is its day in the household's zone.
	second := createEntry(t, a, coretest.Alice, map[string]any{"text": " Sobras ", "day": "2026-11-29 23:30:00.000Z"})
	if r := a.record("meals_menu_entries", second); a.entryDay(second) != "2026-11-30" || r.GetString("text") != "Sobras" || r.GetInt("position") != 1 {
		t.Fatalf("second entry: day %s, text %q, position %d", a.entryDay(second), r.GetString("text"), r.GetInt("position"))
	}
	createEntry(t, a, coretest.Alice, map[string]any{"recipe": recipeCocidoA, "servings": 3})
	createEntry(t, a, coretest.Alice, map[string]any{"text": "Postre"})
	status, body := a.do(http.MethodPost, entriesURL, coretest.Alice, newEntry(map[string]any{"text": "Quinto"}))
	if status != 400 || !strings.Contains(body, "Cada comida o cena admite como máximo 4 platos.") {
		t.Fatalf("fifth dish: %d %s", status, body)
	}
	// Dinner of the same day is another meal.
	createEntry(t, a, coretest.Alice, map[string]any{"text": "Cena fuera", "slot": "dinner"})
}

func TestMenuEntryValidation(t *testing.T) {
	w := mealsWorld(t, true)
	a := newAPI(t, w)
	cases := []struct {
		name   string
		fields map[string]any
		msg    string
	}{
		{"recipe of another house", map[string]any{"recipe": recipeB}, "La receta no existe en esta casa."},
		{"unknown recipe", map[string]any{"recipe": "norecipe0000000"}, "La receta no existe en esta casa."},
		{"neither recipe nor text", map[string]any{"text": "  "}, "Elige una receta o escribe el plato."},
		{"long text", map[string]any{"text": strings.Repeat("a", 61)}, "El plato no puede superar 60 caracteres."},
		{"servings", map[string]any{"recipe": recipeLentejasA, "servings": 51}, "Las raciones deben estar entre 1 y 50."},
		{"no day", map[string]any{"text": "Sobras", "day": ""}, "Elige el día."},
		{"bad slot", map[string]any{"text": "Sobras", "slot": "breakfast"}, "Elige comida o cena."},
	}
	for _, c := range cases {
		status, body := a.do(http.MethodPost, entriesURL, coretest.Alice, newEntry(c.fields))
		if status != 400 || !strings.Contains(body, c.msg) {
			t.Errorf("%s: %d %s, want 400 %q", c.name, status, body, c.msg)
		}
	}
	// The trap user (member of A and C) cannot use B's recipe either.
	if status, _ := a.do(http.MethodPost, entriesURL, coretest.Carol, newEntry(map[string]any{"recipe": recipeB})); status != 400 {
		t.Fatalf("trap user with B's recipe: %d", status)
	}
	if a.count("meals_menu_entries", nil) != 0 {
		t.Fatal("invalid entries were created")
	}

	// Editing: cannot point to another house's recipe; any member edits.
	id := createEntry(t, a, coretest.Alice, map[string]any{"text": "Sobras"})
	if status, body := a.do(http.MethodPatch, entriesURL+"/"+id, coretest.Carol, map[string]any{"recipe": recipeB, "text": ""}); status != 400 || !strings.Contains(body, "La receta no existe en esta casa.") {
		t.Fatalf("update to B's recipe: %d %s", status, body)
	}
	if status, body := a.do(http.MethodPatch, entriesURL+"/"+id, coretest.Carol, map[string]any{"recipe": recipeCocidoA, "created_by": coretest.Carol}); status != 200 {
		t.Fatalf("update to own recipe: %d %s", status, body)
	}
	r := a.record("meals_menu_entries", id)
	if r.GetString("recipe") != recipeCocidoA || r.GetString("text") != "" || r.GetInt("servings") != 2 ||
		r.GetString("created_by") != coretest.Alice || r.GetString("updated_by") != coretest.Carol {
		t.Fatalf("after update: %v", r)
	}
	if status, _ := a.do(http.MethodDelete, entriesURL+"/"+id, coretest.Carol, nil); status != 204 {
		t.Fatal("any member deletes")
	}
}

// Moving a dish to a full meal is refused; moving to another day takes the
// next position there.
func TestMenuEntryMove(t *testing.T) {
	w := mealsWorld(t, true)
	a := newAPI(t, w)
	for i := 0; i < 4; i++ {
		createEntry(t, a, coretest.Alice, map[string]any{"text": "Plato", "day": "2026-12-01"})
	}
	id := createEntry(t, a, coretest.Alice, map[string]any{"text": "Sobras"})
	if status, body := a.do(http.MethodPatch, entriesURL+"/"+id, coretest.Alice, map[string]any{"day": "2026-12-01"}); status != 400 || !strings.Contains(body, "máximo 4 platos") {
		t.Fatalf("move to a full meal: %d %s", status, body)
	}
	createEntry(t, a, coretest.Alice, map[string]any{"text": "Uno", "slot": "dinner"})
	if status, body := a.do(http.MethodPatch, entriesURL+"/"+id, coretest.Alice, map[string]any{"slot": "dinner"}); status != 200 {
		t.Fatalf("move to dinner: %d %s", status, body)
	}
	if r := a.record("meals_menu_entries", id); r.GetString("slot") != "dinner" || r.GetInt("position") != 1 {
		t.Fatalf("moved entry: slot %s position %d", r.GetString("slot"), r.GetInt("position"))
	}
	// Reordering within the meal keeps what the client says (0..3).
	if status, _ := a.do(http.MethodPatch, entriesURL+"/"+id, coretest.Alice, map[string]any{"position": 0}); status != 200 {
		t.Fatal("reorder")
	}
	if status, _ := a.do(http.MethodPatch, entriesURL+"/"+id, coretest.Alice, map[string]any{"position": 4}); status != 400 {
		t.Fatal("position out of range")
	}
}

type copyResult struct {
	Copied int    `json:"copied"`
	Week   string `json:"week"`
}

// D8: copying the previous week fills only the empty meals of the week.
func TestCopyWeek(t *testing.T) {
	w := mealsWorld(t, true)
	a := newAPI(t, w)
	// Previous week (Mon 23 – Sun 29 November).
	a.entry("srcmonlunch0000", coretest.HouseA, "2026-11-23", "lunch", 0, recipeLentejasA, "", 4)
	a.entry("srcmonlunch0001", coretest.HouseA, "2026-11-23", "lunch", 1, "", "Ensalada", 0)
	a.entry("srcweddinner000", coretest.HouseA, "2026-11-25", "dinner", 0, "", "Sobras", 0)
	a.entry("srcsunlunch0000", coretest.HouseA, "2026-11-29", "lunch", 0, recipeCocidoA, "", 6)
	a.entry("srcsunlunch0001", coretest.HouseA, "2026-11-29", "lunch", 1, "", "Flan", 0)
	a.entry("srcb00000000000", coretest.HouseB, "2026-11-24", "lunch", 0, recipeB, "", 4)
	// Outside the previous week: never copied.
	a.entry("srcold000000000", coretest.HouseA, "2026-11-22", "lunch", 0, "", "Domingo anterior", 0)
	// This week (Mon 30 – Sun 6 December): Monday lunch is already planned.
	a.entry("dstmonlunch0000", coretest.HouseA, "2026-11-30", "lunch", 0, "", "Pizza", 0)

	status, body := a.do(http.MethodPost, routeURL(coretest.HouseA, "/menu/copy-week"), coretest.Carol, map[string]any{"week": "2026-12-03"})
	if status != 200 {
		t.Fatalf("copy-week: %d %s", status, body)
	}
	var res copyResult
	a.mustJSON(body, &res)
	if res.Copied != 3 || res.Week != "2026-11-30" {
		t.Fatalf("copy-week = %+v", res)
	}
	thisWeek := func() []string {
		rows, err := a.app.FindRecordsByFilter("meals_menu_entries", "household = {:h} && day >= {:from}", "day,slot,position", 0, 0,
			dbx.Params{"h": coretest.HouseA, "from": "2026-11-30 00:00:00.000Z"})
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, r := range rows {
			if r.GetString("created_by") == coretest.Carol && r.GetString("updated_by") != coretest.Carol {
				t.Fatalf("copy authorship: %v", r)
			}
			out = append(out, a.entryDay(r.Id)+" "+r.GetString("slot")+" "+r.GetString("recipe")+r.GetString("text")+" "+r.GetString("servings"))
		}
		return out
	}
	want := []string{
		"2026-11-30 lunch Pizza 0",
		"2026-12-02 dinner Sobras 0",
		"2026-12-06 lunch " + recipeCocidoA + " 6",
		"2026-12-06 lunch Flan 0",
	}
	if got := thisWeek(); strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("week after copy:\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	// Copying again changes nothing.
	status, body = a.do(http.MethodPost, routeURL(coretest.HouseA, "/menu/copy-week"), coretest.Alice, map[string]any{"week": "2026-11-30"})
	a.mustJSON(body, &res)
	if status != 200 || res.Copied != 0 || len(thisWeek()) != 4 {
		t.Fatalf("second copy: %d %+v", status, res)
	}
	// House B is untouched.
	if a.count("meals_menu_entries", dbx.HashExp{"household": coretest.HouseB}) != 1 {
		t.Fatal("B changed")
	}
	for _, bad := range []any{"", "30/11/2026", "2026-02-30", 7} {
		status, body := a.do(http.MethodPost, routeURL(coretest.HouseA, "/menu/copy-week"), coretest.Alice, map[string]any{"week": bad})
		if status != 400 || !strings.Contains(body, "La semana no es válida.") {
			t.Fatalf("week %v: %d %s", bad, status, body)
		}
	}
}

// Copying across the end of summer time keeps each dish on its weekday,
// stored at 12:00 local (11:00 UTC in winter, 10:00 in summer).
func TestCopyWeekAcrossDST(t *testing.T) {
	w := mealsWorld(t, true)
	a := newAPI(t, w)
	a.entry("srcmon000000000", coretest.HouseA, "2026-10-19", "lunch", 0, "", "Lunes", 0)
	a.entry("srcsun000000000", coretest.HouseA, "2026-10-25", "dinner", 0, "", "Domingo", 0)
	status, body := a.do(http.MethodPost, routeURL(coretest.HouseA, "/menu/copy-week"), coretest.Alice, map[string]any{"week": "2026-10-26"})
	var res copyResult
	a.mustJSON(body, &res)
	if status != 200 || res.Copied != 2 {
		t.Fatalf("copy: %d %s", status, body)
	}
	if got := a.record("meals_menu_entries", "srcmon000000000").GetDateTime("day").String(); got != "2026-10-19 10:00:00.000Z" {
		t.Fatalf("summer source stored %s", got)
	}
	rows, err := a.app.FindRecordsByFilter("meals_menu_entries", "household = {:h} && day >= {:from}", "day", 0, 0,
		dbx.Params{"h": coretest.HouseA, "from": "2026-10-26 00:00:00.000Z"})
	if err != nil || len(rows) != 2 {
		t.Fatalf("copies: %v %v", rows, err)
	}
	if got := rows[0].GetDateTime("day").String(); got != "2026-10-26 11:00:00.000Z" || rows[0].GetString("text") != "Lunes" {
		t.Fatalf("Monday copy stored %s %s", got, rows[0].GetString("text"))
	}
	if got := rows[1].GetDateTime("day").String(); got != "2026-11-01 11:00:00.000Z" || rows[1].GetString("text") != "Domingo" {
		t.Fatalf("Sunday copy stored %s %s", got, rows[1].GetString("text"))
	}
}

// Weeks are in the household's timezone: with a zone far from UTC, the
// stored instants of Monday and Sunday fall on other UTC days.
func TestCopyWeekHouseholdTimezone(t *testing.T) {
	w := mealsWorld(t, true)
	a := newAPI(t, w)
	h := a.record("households", coretest.HouseA)
	h.Set("timezone", "Pacific/Auckland")
	if err := a.app.Save(h); err != nil {
		t.Fatal(err)
	}
	// Created through the API so the day is computed in Auckland.
	createEntry(t, a, coretest.Alice, map[string]any{"text": "Lunes", "day": "2026-11-23"})
	createEntry(t, a, coretest.Alice, map[string]any{"text": "Domingo", "day": "2026-11-29", "slot": "dinner"})
	status, body := a.do(http.MethodPost, routeURL(coretest.HouseA, "/menu/copy-week"), coretest.Alice, map[string]any{"week": "2026-11-30"})
	var res copyResult
	a.mustJSON(body, &res)
	if status != 200 || res.Copied != 2 {
		t.Fatalf("copy: %d %s", status, body)
	}
	rows, err := a.app.FindRecordsByFilter("meals_menu_entries", "household = {:h} && day >= {:from}", "day", 0, 0,
		dbx.Params{"h": coretest.HouseA, "from": "2026-11-29 12:00:00.000Z"})
	if err != nil || len(rows) != 2 {
		t.Fatalf("copies: %v %v", rows, err)
	}
	// 12:00 in Auckland (UTC+13) is 23:00 UTC of the previous day.
	if rows[0].GetDateTime("day").String() != "2026-11-29 23:00:00.000Z" || rows[1].GetDateTime("day").String() != "2026-12-05 23:00:00.000Z" {
		t.Fatalf("copies stored %s, %s", rows[0].GetDateTime("day"), rows[1].GetDateTime("day"))
	}
}
