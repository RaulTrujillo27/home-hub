package assistant_test

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/pocketbase/dbx"

	"github.com/raultrujillo27/home-hub/server/internal/core/coretest"
	"github.com/raultrujillo27/home-hub/server/internal/modules/assistant"
)

type card = map[string]any

func day(t testing.TB, offset int) string {
	return madridToday(t).AddDate(0, 0, offset).Format(time.DateOnly)
}

// CA-6: confirm creates through the public Services, as the actor, without
// calling the model; the result links to each module.
func TestConfirmCreates(t *testing.T) {
	eng := newFakeEngine(t)
	a := newAPI(t, world(t, assistant.Options{URL: eng.srv.URL}))
	items := []card{
		{"kind": "shopping", "name": " Ibuprofeno ", "quantity": 2, "unit": "caja", "list": listFarmaA},
		{"kind": "shopping", "name": "Leche"},
		{"kind": "event", "title": "Dentista", "day": day(t, 3), "time": "17:00", "repeat": "none", "people": []string{coretest.Carol}},
		{"kind": "event", "title": "Cumpleaños", "day": day(t, 10), "ask_who": true},
		{"kind": "chore", "title": "Sacar la basura", "repeat": "weekdays", "weekdays": []string{"thu"}, "people": []string{coretest.Carol}},
		{"kind": "chore", "title": "Limpiar el horno", "repeat": "once"},
		{"kind": "chore", "title": "Tender la ropa", "repeat": "once", "first_day": day(t, 1)},
	}
	status, body := a.confirm(coretest.Alice, coretest.HouseA, items)
	if status != 200 {
		t.Fatalf("confirm → %d %s", status, body)
	}
	var res assistant.ConfirmResult
	a.mustJSON(body, &res)
	if len(res.Created) != len(items) {
		t.Fatalf("created = %s", body)
	}
	wantLinks := []string{"shopping", "shopping", "calendar", "calendar", "chores", "chores", "chores"}
	for i, c := range res.Created {
		if c.Kind != items[i]["kind"] || c.Link != "/h/"+coretest.HouseA+"/"+wantLinks[i] || c.ID == "" {
			t.Errorf("created[%d] = %+v", i, c)
		}
	}
	ibu, err := a.app.FindRecordById("shopping_items", res.Created[0].ID)
	if err != nil || ibu.GetString("name") != "Ibuprofeno" || ibu.GetString("list") != listFarmaA || ibu.GetFloat("quantity") != 2 ||
		ibu.GetString("source") != "manual" || ibu.GetString("added_by") != coretest.Alice {
		t.Fatalf("item = %v %v", ibu, err)
	}
	milk, err := a.app.FindRecordById("shopping_items", res.Created[1].ID)
	if err != nil || milk.GetString("list") != listSuperA {
		t.Fatalf("default list item = %v %v", milk, err)
	}
	ev, err := a.app.FindRecordById("calendar_events", res.Created[2].ID)
	if err != nil || ev.GetString("created_by") != coretest.Alice || ev.GetBool("all_day") || ev.GetString("household") != coretest.HouseA {
		t.Fatalf("event = %v %v", ev, err)
	}
	if allDay, err := a.app.FindRecordById("calendar_events", res.Created[3].ID); err != nil || !allDay.GetBool("all_day") {
		t.Fatalf("all-day event = %v %v", allDay, err)
	}
	task, err := a.app.FindRecordById("chores_tasks", res.Created[4].ID)
	if err != nil || task.GetString("created_by") != coretest.Alice || task.GetString("assign_mode") != "fixed" || task.GetString("repeat") != "weekdays" {
		t.Fatalf("task = %v %v", task, err)
	}
	if n := a.count("activity", dbx.HashExp{"household": coretest.HouseA, "actor": coretest.Alice}); n != 5 {
		t.Errorf("activity events = %d, want 5 (2 events, 3 tasks; manual shopping adds none)", n)
	}
	if eng.callCount() != 0 {
		t.Fatal("confirm called the model")
	}
}

// Dates are household-local and saved in UTC, also on DST change days.
func TestConfirmDST(t *testing.T) {
	a := newAPI(t, world(t, assistant.Options{}))
	y := madridToday(t).Year() + 1
	lastSunday := func(m time.Month) string {
		d := time.Date(y, m+1, 0, 0, 0, 0, 0, time.UTC)
		for d.Weekday() != time.Sunday {
			d = d.AddDate(0, 0, -1)
		}
		return d.Format(time.DateOnly)
	}
	cases := []struct{ day, want string }{
		{lastSunday(time.March), lastSunday(time.March) + " 08:00:00.000Z"},     // 10:00 CEST
		{lastSunday(time.October), lastSunday(time.October) + " 09:00:00.000Z"}, // 10:00 CET
	}
	for _, c := range cases {
		status, body := a.confirm(coretest.Alice, coretest.HouseA, []card{{"kind": "event", "title": "Cita", "day": c.day, "time": "10:00"}})
		if status != 200 {
			t.Fatalf("confirm → %d %s", status, body)
		}
		var res assistant.ConfirmResult
		a.mustJSON(body, &res)
		ev, err := a.app.FindRecordById("calendar_events", res.Created[0].ID)
		if err != nil || ev.GetDateTime("start").String() != c.want {
			t.Errorf("%s 10:00 saved as %v (%v), want %s", c.day, ev.GetDateTime("start"), err, c.want)
		}
	}
}

// CA-6, D5: everything is validated again; one bad card saves nothing and
// is reported by index.
func TestConfirmValidation(t *testing.T) {
	a := newAPI(t, world(t, assistant.Options{}))
	ok := card{"kind": "shopping", "name": "Pan"}
	cases := []struct {
		name  string
		bad   card
		msg   string
		index string
	}{
		{"unknown kind", card{"kind": "expense", "title": "Luz"}, "Tarjeta 2: La tarjeta no es válida.", `"index":1`},
		{"field of another kind", card{"kind": "shopping", "name": "Sal", "day": day(t, 1)}, "Tarjeta 2: La tarjeta no es válida.", `"index":1`},
		{"empty name", card{"kind": "shopping", "name": "  "}, "Tarjeta 2: Falta el nombre.", `"index":1`},
		{"long name", card{"kind": "shopping", "name": strings.Repeat("a", 101)}, "Tarjeta 2: El nombre no puede tener más de 100 caracteres.", `"index":1`},
		{"negative quantity", card{"kind": "shopping", "name": "Sal", "quantity": -1}, "Tarjeta 2: La cantidad no es válida.", `"index":1`},
		{"event without day", card{"kind": "event", "title": "Cena"}, "Tarjeta 2: Elige el día.", `"index":1`},
		{"bad day", card{"kind": "event", "title": "Cena", "day": "mañana"}, "Tarjeta 2: La fecha no es válida.", `"index":1`},
		{"bad time", card{"kind": "event", "title": "Cena", "day": day(t, 1), "time": "5pm"}, "Tarjeta 2: La hora no es válida.", `"index":1`},
		{"bad event repeat", card{"kind": "event", "title": "Cena", "day": day(t, 1), "repeat": "weekdays"}, "Tarjeta 2: La repetición no es válida.", `"index":1`},
		{"long chore title", card{"kind": "chore", "title": strings.Repeat("t", 61)}, "Tarjeta 2: El nombre no puede tener más de 60 caracteres.", `"index":1`},
		{"bad chore repeat", card{"kind": "chore", "title": "Regar", "repeat": "yearly"}, "Tarjeta 2: La repetición no es válida.", `"index":1`},
		{"duplicate person", card{"kind": "chore", "title": "Regar", "people": []string{coretest.Alice, coretest.Alice}}, "Tarjeta 2: Esa persona no es de esta casa.", `"index":1`},
		// Checked by the chores Service, mapped to the card.
		{"weekdays without days", card{"kind": "chore", "title": "Regar", "repeat": "weekdays"}, "Tarjeta 2: Elige al menos un día de la semana.", `"index":1`},
		{"once first day in the past", card{"kind": "chore", "title": "Regar", "repeat": "once", "first_day": day(t, -1)}, "Tarjeta 2: La fecha no puede ser anterior a hoy.", `"index":1`},
		{"once bad first day", card{"kind": "chore", "title": "Regar", "repeat": "once", "first_day": "mañana"}, "Tarjeta 2: La fecha no es válida.", `"index":1`},
		{"first day in the past", card{"kind": "chore", "title": "Regar", "repeat": "every_days", "interval_days": 2, "first_day": day(t, -1)}, "Tarjeta 2: La primera vez no puede ser anterior a hoy.", `"index":1`},
	}
	before := a.created()
	for _, c := range cases {
		status, body := a.confirm(coretest.Alice, coretest.HouseA, []card{ok, c.bad})
		if status != 400 || !strings.Contains(body, c.msg) || !strings.Contains(body, c.index) {
			t.Errorf("%s → %d %s", c.name, status, body)
		}
	}
	for name, body := range map[string]any{
		"no items": map[string]any{"items": []card{}},
		"21 items": map[string]any{"items": func() []card {
			s := make([]card, 21)
			for i := range s {
				s[i] = ok
			}
			return s
		}()},
		"unknown field":   map[string]any{"items": []card{ok}, "text": "compra pan"},
		"unknown in card": `{"items":[{"kind":"shopping","name":"Pan","household":"` + coretest.HouseB + `"}]}`,
	} {
		if status, resp := a.do(http.MethodPost, base(coretest.HouseA)+"/confirm", coretest.Alice, body); status != 400 {
			t.Errorf("%s → %d %s", name, status, resp)
		}
	}
	if a.created() != before {
		t.Fatalf("something was saved: %v → %v", before, a.created())
	}
}

// D5: all or nothing, also when the failure comes from a Service inside the
// transaction after other cards were already written.
func TestConfirmAllOrNothing(t *testing.T) {
	a := newAPI(t, world(t, assistant.Options{}))
	before := a.created()
	items := []card{
		{"kind": "shopping", "name": "Pan"},
		{"kind": "event", "title": "Cena", "day": day(t, 2)},
		{"kind": "chore", "title": "Regar", "repeat": "every_days", "interval_days": 400},
	}
	status, body := a.confirm(coretest.Alice, coretest.HouseA, items)
	if status != 400 || !strings.Contains(body, "Tarjeta 3: ") || !strings.Contains(body, `"index":2`) {
		t.Fatalf("confirm → %d %s", status, body)
	}
	if a.created() != before || a.count("shopping_lists", nil) != 3 {
		t.Fatalf("partial save: %v → %v", before, a.created())
	}
}

// CA-7: confirm never writes in another household nor uses its lists or
// people; a target module disabled is a 403 on its card and nothing saved.
func TestConfirmIsolation(t *testing.T) {
	a := newAPI(t, world(t, assistant.Options{}))
	before := a.created()
	pan := card{"kind": "shopping", "name": "Pan"}
	cases := []struct {
		name, user, house string
		items             []card
		status            int
		msg               string
	}{
		{"list of B", coretest.Alice, coretest.HouseA, []card{pan, {"kind": "shopping", "name": "Sal", "list": listB}}, 400, "Tarjeta 2: Esa lista no es de esta casa."},
		{"unknown list", coretest.Alice, coretest.HouseA, []card{{"kind": "shopping", "name": "Sal", "list": "nolist000000000"}}, 400, "Tarjeta 1: Esa lista no es de esta casa."},
		{"person of B in an event", coretest.Alice, coretest.HouseA, []card{pan, {"kind": "event", "title": "Cena", "day": day(t, 1), "people": []string{coretest.Bob}}}, 400, "Tarjeta 2: Esa persona no es de esta casa."},
		{"person of B in a chore", coretest.Alice, coretest.HouseA, []card{pan, {"kind": "chore", "title": "Regar", "people": []string{coretest.Alice, coretest.Bob}}}, 400, "Tarjeta 2: Esa persona no es de esta casa."},
		{"admin as a person", coretest.Alice, coretest.HouseA, []card{{"kind": "chore", "title": "Regar", "people": []string{coretest.Admin}}}, 400, "Tarjeta 1: Esa persona no es de esta casa."},
		{"Bob writes in A", coretest.Bob, coretest.HouseA, []card{pan}, 403, "No tienes acceso a esta casa."},
		{"Alice writes in B", coretest.Alice, coretest.HouseB, []card{pan}, 403, "No tienes acceso a esta casa."},
		{"Carol writes in B with A's list", coretest.Carol, coretest.HouseB, []card{{"kind": "shopping", "name": "Sal", "list": listFarmaA}}, 403, "No tienes acceso a esta casa."},
		{"Bob uses A's list in B", coretest.Bob, coretest.HouseB, []card{{"kind": "shopping", "name": "Sal", "list": listFarmaA}}, 400, "Tarjeta 1: Esa lista no es de esta casa."},
		{"Bob assigns Alice in B", coretest.Bob, coretest.HouseB, []card{{"kind": "event", "title": "Cena", "day": day(t, 1), "people": []string{coretest.Alice}}}, 400, "Tarjeta 1: Esa persona no es de esta casa."},
		{"anonymous", "", coretest.HouseA, []card{pan}, 401, ""},
	}
	for _, c := range cases {
		status, body := a.confirm(c.user, c.house, c.items)
		if status != c.status || !strings.Contains(body, c.msg) {
			t.Errorf("%s → %d %s", c.name, status, body)
		}
	}
	if a.created() != before {
		t.Fatalf("something was saved: %v → %v", before, a.created())
	}

	// A member who left between proposal and confirmation.
	m, err := a.app.FindRecordById("memberships", coretest.MembershipCarolA)
	if err != nil {
		t.Fatal(err)
	}
	if err := a.app.Delete(m); err != nil {
		t.Fatal(err)
	}
	if status, body := a.confirm(coretest.Alice, coretest.HouseA, []card{pan, {"kind": "chore", "title": "Regar", "people": []string{coretest.Carol}}}); status != 400 || !strings.Contains(body, "Tarjeta 2: Esa persona no es de esta casa.") {
		t.Errorf("member who left → %d %s", status, body)
	}

	// A target module disabled between proposal and confirmation (D5).
	if _, err := a.app.DB().NewQuery("UPDATE household_modules SET enabled = FALSE WHERE household = {:h} AND module_id = 'calendar'").
		Bind(dbx.Params{"h": coretest.HouseA}).Execute(); err != nil {
		t.Fatal(err)
	}
	status, body := a.confirm(coretest.Alice, coretest.HouseA, []card{pan, {"kind": "event", "title": "Cena", "day": day(t, 1)}})
	if status != 403 || !strings.Contains(body, "Tarjeta 2: El calendario no está activado en esta casa.") || !strings.Contains(body, `"index":1`) {
		t.Errorf("calendar disabled → %d %s", status, body)
	}
	if a.created() != before {
		t.Fatalf("something was saved: %v → %v", before, a.created())
	}
}
