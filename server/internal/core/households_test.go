package core_test

import (
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tests"

	"github.com/raultrujillo27/home-hub/server/internal/core/coretest"
)

const (
	householdsURL = "/api/hub/households"
	publicURL     = "https://hub.example.test"
	notAllowed    = "No tienes permiso para gestionar esta casa"
	noHouse       = "nohouse00000000"
)

func membersURL(house string) string { return householdsURL + "/" + house + "/members" }

func memberURL(house, user string) string { return membersURL(house) + "/" + user }

func roleURL(house, user string) string { return memberURL(house, user) + "/role" }

// checks combines several AfterTestFunc assertions.
func checks(fns ...func(testing.TB, *tests.TestApp, *http.Response)) func(testing.TB, *tests.TestApp, *http.Response) {
	return func(t testing.TB, app *tests.TestApp, res *http.Response) {
		for _, f := range fns {
			f(t, app, res)
		}
	}
}

func countIs(collection string, want int) func(testing.TB, *tests.TestApp, *http.Response) {
	return func(t testing.TB, app *tests.TestApp, _ *http.Response) {
		t.Helper()
		n, err := app.CountRecords(collection)
		if err != nil {
			t.Fatal(err)
		}
		if int(n) != want {
			t.Fatalf("%s = %d, want %d", collection, n, want)
		}
	}
}

func findMembership(t testing.TB, app core.App, house, user string) (*core.Record, error) {
	t.Helper()
	return app.FindFirstRecordByFilter("memberships", "household = {:h} && user = {:u}", dbx.Params{"h": house, "u": user})
}

func membershipRole(house, user, want string) func(testing.TB, *tests.TestApp, *http.Response) {
	return func(t testing.TB, app *tests.TestApp, _ *http.Response) {
		t.Helper()
		m, err := findMembership(t, app, house, user)
		if want == "" {
			if err == nil {
				t.Fatalf("membership %s/%s still exists", house, user)
			}
			return
		}
		if err != nil {
			t.Fatalf("membership %s/%s: %v", house, user, err)
		}
		if got := m.GetString("role"); got != want {
			t.Fatalf("role = %q, want %q", got, want)
		}
	}
}

func userExists(id string) func(testing.TB, *tests.TestApp, *http.Response) {
	return func(t testing.TB, app *tests.TestApp, _ *http.Response) {
		t.Helper()
		if _, err := app.FindRecordById("users", id); err != nil {
			t.Fatalf("user %s should still exist: %v", id, err)
		}
	}
}

func noMail(t testing.TB, app *tests.TestApp, _ *http.Response) {
	t.Helper()
	if n := app.TestMailer.TotalSend(); n != 0 {
		t.Fatalf("emails sent = %d, want 0", n)
	}
}

func run(t *testing.T, w *coretest.World, scenarios []tests.ApiScenario) {
	t.Helper()
	for _, s := range scenarios {
		if s.TestAppFactory == nil {
			s.TestAppFactory = w.App
		} else {
			s.DisableTestAppCleanup = true // shared app: cleaned up by sharedApp
		}
		s.Test(t)
	}
}

func TestCreateHousehold(t *testing.T) {
	w := coretest.NewWorld(t, nil)
	valid := map[string]any{"name": " Casa Nueva ", "icon": "🏠", "timezone": "Europe/Madrid", "currency": "eur"}
	with := func(k string, v any) map[string]any {
		d := map[string]any{}
		for key, val := range valid {
			d[key] = val
		}
		d[k] = v
		return d
	}
	unchanged := countIs("households", 3)
	run(t, w, []tests.ApiScenario{
		{Name: "anonymous", Method: http.MethodPost, URL: householdsURL, Body: coretest.Body(t, valid), ExpectedStatus: 401, ExpectedContent: []string{`"data":{}`}, AfterTestFunc: unchanged},
		{Name: "owner", Method: http.MethodPost, URL: householdsURL, Body: coretest.Body(t, valid), Headers: w.Auth(coretest.Alice), ExpectedStatus: 403, ExpectedContent: []string{`"data":{}`}, AfterTestFunc: unchanged},
		{Name: "member", Method: http.MethodPost, URL: householdsURL, Body: coretest.Body(t, valid), Headers: w.Auth(coretest.Carol), ExpectedStatus: 403, ExpectedContent: []string{`"data":{}`}, AfterTestFunc: unchanged},
		{
			Name: "admin creates", Method: http.MethodPost, URL: householdsURL, Body: coretest.Body(t, valid), Headers: w.Auth(coretest.Admin),
			ExpectedStatus:  200,
			ExpectedContent: []string{`"name":"Casa Nueva"`, `"timezone":"Europe/Madrid"`, `"currency":"EUR"`, `"created_by":"` + coretest.Admin + `"`},
			AfterTestFunc:   checks(countIs("households", 4), countIs("memberships", 4)),
		},
		{Name: "admin: UTC is valid", Method: http.MethodPost, URL: householdsURL, Body: coretest.Body(t, with("timezone", "UTC")), Headers: w.Auth(coretest.Admin), ExpectedStatus: 200, ExpectedContent: []string{`"timezone":"UTC"`}},
		{Name: "admin: unknown timezone", Method: http.MethodPost, URL: householdsURL, Body: coretest.Body(t, with("timezone", "Mars/Olympus")), Headers: w.Auth(coretest.Admin), ExpectedStatus: 400, ExpectedContent: []string{"zona horaria"}, AfterTestFunc: unchanged},
		{Name: "admin: Local timezone", Method: http.MethodPost, URL: householdsURL, Body: coretest.Body(t, with("timezone", "Local")), Headers: w.Auth(coretest.Admin), ExpectedStatus: 400, ExpectedContent: []string{"zona horaria"}, AfterTestFunc: unchanged},
		{Name: "admin: empty timezone", Method: http.MethodPost, URL: householdsURL, Body: coretest.Body(t, with("timezone", "")), Headers: w.Auth(coretest.Admin), ExpectedStatus: 400, ExpectedContent: []string{"zona horaria"}, AfterTestFunc: unchanged},
		{Name: "admin: unknown currency", Method: http.MethodPost, URL: householdsURL, Body: coretest.Body(t, with("currency", "XYZ")), Headers: w.Auth(coretest.Admin), ExpectedStatus: 400, ExpectedContent: []string{"moneda"}, AfterTestFunc: unchanged},
		{Name: "admin: malformed currency", Method: http.MethodPost, URL: householdsURL, Body: coretest.Body(t, with("currency", "EURO")), Headers: w.Auth(coretest.Admin), ExpectedStatus: 400, ExpectedContent: []string{"moneda"}, AfterTestFunc: unchanged},
		{Name: "admin: empty name", Method: http.MethodPost, URL: householdsURL, Body: coretest.Body(t, with("name", "  ")), Headers: w.Auth(coretest.Admin), ExpectedStatus: 400, ExpectedContent: []string{"nombre"}, AfterTestFunc: unchanged},
		{Name: "admin: name with control characters", Method: http.MethodPost, URL: householdsURL, Body: coretest.Body(t, with("name", "Casa\r\nBcc: x")), Headers: w.Auth(coretest.Admin), ExpectedStatus: 400, ExpectedContent: []string{"nombre"}, AfterTestFunc: unchanged},
		{Name: "admin: name too long", Method: http.MethodPost, URL: householdsURL, Body: coretest.Body(t, with("name", strings.Repeat("x", 101))), Headers: w.Auth(coretest.Admin), ExpectedStatus: 400, ExpectedContent: []string{"nombre"}, AfterTestFunc: unchanged},
		{Name: "admin: icon too long", Method: http.MethodPost, URL: householdsURL, Body: coretest.Body(t, with("icon", strings.Repeat("x", 33))), Headers: w.Auth(coretest.Admin), ExpectedStatus: 400, ExpectedContent: []string{"icono"}, AfterTestFunc: unchanged},
	})
}

func TestAddMemberPermissions(t *testing.T) {
	w := coretest.NewWorld(t, nil)
	body := func() *strings.Reader {
		return coretest.Body(t, map[string]any{"email": "nueva@example.test", "name": "Nueva"})
	}
	nothing := checks(countIs("users", 4), countIs("memberships", 4), noMail)
	run(t, w, []tests.ApiScenario{
		{Name: "anonymous", Method: http.MethodPost, URL: membersURL(coretest.HouseA), Body: body(), ExpectedStatus: 401, ExpectedContent: []string{`"data":{}`}, AfterTestFunc: nothing},
		{Name: "member of the house", Method: http.MethodPost, URL: membersURL(coretest.HouseA), Body: body(), Headers: w.Auth(coretest.Carol), ExpectedStatus: 403, ExpectedContent: []string{notAllowed}, AfterTestFunc: nothing},
		{Name: "owner of another house", Method: http.MethodPost, URL: membersURL(coretest.HouseA), Body: body(), Headers: w.Auth(coretest.Bob), ExpectedStatus: 403, ExpectedContent: []string{notAllowed}, AfterTestFunc: nothing},
		// Same answer as for a foreign house: non-admins cannot probe which houses exist.
		{Name: "owner on a missing house", Method: http.MethodPost, URL: membersURL(noHouse), Body: body(), Headers: w.Auth(coretest.Bob), ExpectedStatus: 403, ExpectedContent: []string{notAllowed}, AfterTestFunc: nothing},
		{Name: "admin on a missing house", Method: http.MethodPost, URL: membersURL(noHouse), Body: body(), Headers: w.Auth(coretest.Admin), ExpectedStatus: 404, ExpectedContent: []string{`"data":{}`}, AfterTestFunc: nothing},
		{Name: "owner of the house", Method: http.MethodPost, URL: membersURL(coretest.HouseA), Body: body(), Headers: w.Auth(coretest.Alice), ExpectedStatus: 200, ExpectedContent: []string{`"role":"member"`}, AfterTestFunc: checks(countIs("users", 5), countIs("memberships", 5))},
		{Name: "admin without membership", Method: http.MethodPost, URL: membersURL(coretest.HouseB), Body: body(), Headers: w.Auth(coretest.Admin), ExpectedStatus: 200, ExpectedContent: []string{`"role":"member"`}, AfterTestFunc: checks(countIs("users", 5), countIs("memberships", 5))},
	})
}

func TestAddMemberNewUser(t *testing.T) {
	t.Setenv("HUB_PUBLIC_URL", publicURL+"/")
	w := coretest.NewWorld(t, nil)
	run(t, w, []tests.ApiScenario{{
		Name: "owner adds a new email (mixed case and spaces)", Method: http.MethodPost, URL: membersURL(coretest.HouseA),
		Body:            coretest.Body(t, map[string]any{"email": "  Nueva.Persona@Example.TEST ", "name": " Nueva "}),
		Headers:         w.Auth(coretest.Alice),
		ExpectedStatus:  200,
		ExpectedContent: []string{`"link":"` + publicURL + `"`, `"emailSent":true`, `"role":"member"`, `"added_by":"` + coretest.Alice + `"`},
		AfterTestFunc: func(t testing.TB, app *tests.TestApp, _ *http.Response) {
			u, err := app.FindAuthRecordByEmail("users", "nueva.persona@example.test")
			if err != nil {
				t.Fatalf("new user not found by normalized email: %v", err)
			}
			if u.GetString("name") != "Nueva" || u.GetString("platform_role") != "user" {
				t.Fatalf("user = name %q role %q", u.GetString("name"), u.GetString("platform_role"))
			}
			if u.ValidatePassword("") {
				t.Fatal("new user must have a random password")
			}
			m, err := findMembership(t, app, coretest.HouseA, u.Id)
			if err != nil {
				t.Fatal(err)
			}
			if m.GetString("role") != "member" || m.GetString("added_by") != coretest.Alice {
				t.Fatalf("membership role %q added_by %q", m.GetString("role"), m.GetString("added_by"))
			}
			if n := app.TestMailer.TotalSend(); n != 1 {
				t.Fatalf("emails sent = %d, want 1", n)
			}
			msg := app.TestMailer.LastMessage()
			if len(msg.To) != 1 || msg.To[0].Address != "nueva.persona@example.test" {
				t.Fatalf("welcome email to %v", msg.To)
			}
			if !strings.Contains(msg.Subject, coretest.HouseA) {
				t.Fatalf("subject %q should name the house", msg.Subject)
			}
			for _, want := range []string{"Hola Nueva", "te ha añadido", publicURL, "código"} {
				if !strings.Contains(msg.HTML, want) {
					t.Fatalf("welcome email missing %q:\n%s", want, msg.HTML)
				}
			}
		},
	}})
}

func TestAddMemberCannotLoginWithPassword(t *testing.T) {
	w := coretest.NewWorld(t, nil)
	app := sharedApp(t, w)
	run(t, w, []tests.ApiScenario{
		{Name: "add", Method: http.MethodPost, URL: membersURL(coretest.HouseA), Body: coretest.Body(t, map[string]any{"email": "nueva@example.test", "name": "Nueva"}), Headers: w.Auth(coretest.Alice), ExpectedStatus: 200, ExpectedContent: []string{`"emailSent":true`}, TestAppFactory: app},
		{Name: "password login", Method: http.MethodPost, URL: "/api/collections/users/auth-with-password", Body: coretest.Body(t, map[string]any{"identity": "nueva@example.test", "password": ""}), ExpectedStatus: 403, NotExpectedContent: []string{`"token"`}, TestAppFactory: app},
	})
}

func TestAddMemberExistingUser(t *testing.T) {
	w := coretest.NewWorld(t, nil)
	run(t, w, []tests.ApiScenario{
		{
			Name: "existing account (uppercase) joins without changes to the account", Method: http.MethodPost, URL: membersURL(coretest.HouseA),
			Body:    coretest.Body(t, map[string]any{"email": " " + strings.ToUpper(coretest.Bob) + "@EXAMPLE.TEST", "name": "Otro nombre"}),
			Headers: w.Auth(coretest.Alice), ExpectedStatus: 200, ExpectedContent: []string{`"user":"` + coretest.Bob + `"`, `"emailSent":true`},
			AfterTestFunc: checks(countIs("users", 4), membershipRole(coretest.HouseA, coretest.Bob, "member"), membershipRole(coretest.HouseB, coretest.Bob, "owner"),
				func(t testing.TB, app *tests.TestApp, _ *http.Response) {
					u, err := app.FindRecordById("users", coretest.Bob)
					if err != nil {
						t.Fatal(err)
					}
					if u.GetString("name") != coretest.Bob {
						t.Fatalf("existing name overwritten: %q", u.GetString("name"))
					}
				}),
		},
		{Name: "already a member", Method: http.MethodPost, URL: membersURL(coretest.HouseA), Body: coretest.Body(t, map[string]any{"email": coretest.Carol + "@example.test", "name": "Carol"}), Headers: w.Auth(coretest.Alice), ExpectedStatus: 400, ExpectedContent: []string{"Ya es miembro de esta casa"}, AfterTestFunc: checks(countIs("memberships", 4), noMail)},
		{Name: "already a member (mixed case)", Method: http.MethodPost, URL: membersURL(coretest.HouseA), Body: coretest.Body(t, map[string]any{"email": "  USERCAROL000000@Example.Test", "name": "Carol"}), Headers: w.Auth(coretest.Alice), ExpectedStatus: 400, ExpectedContent: []string{"Ya es miembro de esta casa"}, AfterTestFunc: checks(countIs("memberships", 4), noMail)},
		{Name: "invalid email", Method: http.MethodPost, URL: membersURL(coretest.HouseA), Body: coretest.Body(t, map[string]any{"email": "Nueva <nueva@example.test>", "name": "Nueva"}), Headers: w.Auth(coretest.Alice), ExpectedStatus: 400, ExpectedContent: []string{"email"}, AfterTestFunc: checks(countIs("users", 4), noMail)},
		{Name: "missing name", Method: http.MethodPost, URL: membersURL(coretest.HouseA), Body: coretest.Body(t, map[string]any{"email": "nueva@example.test", "name": " "}), Headers: w.Auth(coretest.Alice), ExpectedStatus: 400, ExpectedContent: []string{"nombre"}, AfterTestFunc: checks(countIs("users", 4), noMail)},
	})
}

func TestAddMemberEmailFailureKeepsMembership(t *testing.T) {
	w := coretest.NewWorld(t, nil)
	run(t, w, []tests.ApiScenario{{
		Name: "smtp down", Method: http.MethodPost, URL: membersURL(coretest.HouseA),
		Body: coretest.Body(t, map[string]any{"email": "nueva@example.test", "name": "Nueva"}), Headers: w.Auth(coretest.Alice),
		BeforeTestFunc: func(t testing.TB, app *tests.TestApp, _ *core.ServeEvent) {
			app.Settings().Meta.AppURL = "https://pb.example.test"
			app.OnMailerSend().BindFunc(func(e *core.MailerEvent) error {
				return errors.New("dial tcp 10.0.0.1:587: secret-smtp-detail")
			})
		},
		ExpectedStatus:     200,
		ExpectedContent:    []string{`"emailSent":false`, `"link":"https://pb.example.test"`, "No se pudo enviar el correo de bienvenida"},
		NotExpectedContent: []string{"secret-smtp-detail", "10.0.0.1"},
		AfterTestFunc:      checks(countIs("users", 5), countIs("memberships", 5)),
	}})
}

// A concurrent add of the same person wins the race between the duplicate
// check and the insert: the UNIQUE(user, household) clash maps to the same 400.
func TestAddMemberUniqueClash(t *testing.T) {
	w := coretest.NewWorld(t, nil)
	run(t, w, []tests.ApiScenario{{
		Name: "unique index clash", Method: http.MethodPost, URL: membersURL(coretest.HouseA),
		Body: coretest.Body(t, map[string]any{"email": "nueva@example.test", "name": "Nueva"}), Headers: w.Auth(coretest.Alice),
		BeforeTestFunc: func(t testing.TB, app *tests.TestApp, _ *core.ServeEvent) {
			raced := false
			app.OnRecordCreate("memberships").BindFunc(func(e *core.RecordEvent) error {
				if !raced {
					raced = true
					dup := core.NewRecord(e.Record.Collection())
					dup.Load(map[string]any{"user": e.Record.GetString("user"), "household": e.Record.GetString("household"), "role": "member"})
					if err := e.App.Save(dup); err != nil {
						return err
					}
				}
				return e.Next()
			})
		},
		ExpectedStatus: 400, ExpectedContent: []string{"Ya es miembro de esta casa"},
		AfterTestFunc: checks(countIs("users", 4), countIs("memberships", 4), noMail),
	}})
}

func TestSuperuserTokenRejected(t *testing.T) {
	var token string
	w := coretest.NewWorld(t, func(app core.App) error {
		c, err := app.FindCollectionByNameOrId(core.CollectionNameSuperusers)
		if err != nil {
			return err
		}
		su := core.NewRecord(c)
		su.SetEmail("root@example.test")
		su.SetRandomPassword()
		if err := app.Save(su); err != nil {
			return err
		}
		token, err = su.NewAuthToken()
		return err
	})
	auth := map[string]string{"Authorization": token}
	body := func(d map[string]any) *strings.Reader { return coretest.Body(t, d) }
	run(t, w, []tests.ApiScenario{
		{Name: "create household", Method: http.MethodPost, URL: householdsURL, Body: body(map[string]any{"name": "x", "timezone": "UTC", "currency": "EUR"}), Headers: auth, ExpectedStatus: 401, ExpectedContent: []string{`"data":{}`}, AfterTestFunc: countIs("households", 3)},
		{Name: "add member", Method: http.MethodPost, URL: membersURL(coretest.HouseA), Body: body(map[string]any{"email": "nueva@example.test", "name": "Nueva"}), Headers: auth, ExpectedStatus: 401, ExpectedContent: []string{`"data":{}`}, AfterTestFunc: countIs("memberships", 4)},
		{Name: "remove member", Method: http.MethodDelete, URL: memberURL(coretest.HouseA, coretest.Carol), Headers: auth, ExpectedStatus: 401, ExpectedContent: []string{`"data":{}`}, AfterTestFunc: membershipRole(coretest.HouseA, coretest.Carol, "member")},
		{Name: "set role", Method: http.MethodPatch, URL: roleURL(coretest.HouseA, coretest.Carol), Body: body(map[string]any{"role": "owner"}), Headers: auth, ExpectedStatus: 401, ExpectedContent: []string{`"data":{}`}, AfterTestFunc: membershipRole(coretest.HouseA, coretest.Carol, "member")},
	})
}

func TestAddMemberIsTransactional(t *testing.T) {
	w := coretest.NewWorld(t, nil)
	run(t, w, []tests.ApiScenario{{
		Name: "membership fails: no orphan user", Method: http.MethodPost, URL: membersURL(coretest.HouseA),
		Body: coretest.Body(t, map[string]any{"email": "nueva@example.test", "name": "Nueva"}), Headers: w.Auth(coretest.Alice),
		BeforeTestFunc: func(t testing.TB, app *tests.TestApp, _ *core.ServeEvent) {
			app.OnRecordCreate("memberships").BindFunc(func(e *core.RecordEvent) error {
				return errors.New("boom")
			})
		},
		ExpectedStatus: 400, ExpectedContent: []string{`"data":{}`},
		AfterTestFunc: checks(countIs("users", 4), countIs("memberships", 4), noMail, func(t testing.TB, app *tests.TestApp, _ *http.Response) {
			if _, err := app.FindAuthRecordByEmail("users", "nueva@example.test"); err == nil {
				t.Fatal("orphan user left behind")
			}
		}),
	}})
}

func TestAddedMemberSeesOnlyTheirHouse(t *testing.T) {
	w := coretest.NewWorld(t, nil)
	factory := sharedApp(t, w)
	var token string
	run(t, w, []tests.ApiScenario{
		{
			Name: "add", Method: http.MethodPost, URL: membersURL(coretest.HouseA), Body: coretest.Body(t, map[string]any{"email": "nueva@example.test", "name": "Nueva"}),
			Headers: w.Auth(coretest.Alice), ExpectedStatus: 200, ExpectedContent: []string{`"emailSent":true`}, TestAppFactory: factory,
			AfterTestFunc: func(t testing.TB, app *tests.TestApp, _ *http.Response) {
				u, err := app.FindAuthRecordByEmail("users", "nueva@example.test")
				if err != nil {
					t.Fatal(err)
				}
				if token, err = u.NewAuthToken(); err != nil {
					t.Fatal(err)
				}
			},
		},
	})
	auth := map[string]string{"Authorization": token}
	api := "/api/collections/"
	run(t, w, []tests.ApiScenario{
		{Name: "lists only A", Method: http.MethodGet, URL: api + "households/records", Headers: auth, ExpectedStatus: 200, ExpectedContent: []string{coretest.HouseA, `"totalItems":1`}, NotExpectedContent: []string{coretest.HouseB, coretest.HouseC}, TestAppFactory: factory},
		{Name: "cannot view B", Method: http.MethodGet, URL: api + "households/records/" + coretest.HouseB, Headers: auth, ExpectedStatus: 404, ExpectedContent: []string{`"data":{}`}, TestAppFactory: factory},
		{Name: "sees A memberships only", Method: http.MethodGet, URL: api + "memberships/records", Headers: auth, ExpectedStatus: 200, ExpectedContent: []string{coretest.MembershipAliceA}, NotExpectedContent: []string{coretest.MembershipBobB, coretest.MembershipCarolC}, TestAppFactory: factory},
		{Name: "cannot manage members", Method: http.MethodPost, URL: membersURL(coretest.HouseA), Body: coretest.Body(t, map[string]any{"email": "otra@example.test", "name": "Otra"}), Headers: auth, ExpectedStatus: 403, ExpectedContent: []string{notAllowed}, TestAppFactory: factory},
	})
}

func TestRemoveMember(t *testing.T) {
	w := coretest.NewWorld(t, nil)
	carolA := membershipRole(coretest.HouseA, coretest.Carol, "member")
	run(t, w, []tests.ApiScenario{
		{Name: "anonymous", Method: http.MethodDelete, URL: memberURL(coretest.HouseA, coretest.Carol), ExpectedStatus: 401, ExpectedContent: []string{`"data":{}`}, AfterTestFunc: carolA},
		{Name: "member of the house", Method: http.MethodDelete, URL: memberURL(coretest.HouseA, coretest.Alice), Headers: w.Auth(coretest.Carol), ExpectedStatus: 403, ExpectedContent: []string{notAllowed}, AfterTestFunc: membershipRole(coretest.HouseA, coretest.Alice, "owner")},
		{Name: "member removing themselves", Method: http.MethodDelete, URL: memberURL(coretest.HouseA, coretest.Carol), Headers: w.Auth(coretest.Carol), ExpectedStatus: 403, ExpectedContent: []string{notAllowed}, AfterTestFunc: carolA},
		{Name: "owner of another house", Method: http.MethodDelete, URL: memberURL(coretest.HouseA, coretest.Carol), Headers: w.Auth(coretest.Bob), ExpectedStatus: 403, ExpectedContent: []string{notAllowed}, AfterTestFunc: carolA},
		// Carol owns C but only as member in A: she cannot act on A from C.
		{Name: "owner of C acting on A", Method: http.MethodDelete, URL: memberURL(coretest.HouseA, coretest.Alice), Headers: w.Auth(coretest.Carol), ExpectedStatus: 403, ExpectedContent: []string{notAllowed}, AfterTestFunc: membershipRole(coretest.HouseA, coretest.Alice, "owner")},
		{Name: "owner on a missing house", Method: http.MethodDelete, URL: memberURL(noHouse, coretest.Carol), Headers: w.Auth(coretest.Bob), ExpectedStatus: 403, ExpectedContent: []string{notAllowed}},
		{Name: "admin on a missing house", Method: http.MethodDelete, URL: memberURL(noHouse, coretest.Carol), Headers: w.Auth(coretest.Admin), ExpectedStatus: 404, ExpectedContent: []string{`"data":{}`}},
		{Name: "owner: not a member", Method: http.MethodDelete, URL: memberURL(coretest.HouseA, coretest.Bob), Headers: w.Auth(coretest.Alice), ExpectedStatus: 404, ExpectedContent: []string{"no es miembro"}, AfterTestFunc: countIs("memberships", 4)},
		{Name: "owner removes a member", Method: http.MethodDelete, URL: memberURL(coretest.HouseA, coretest.Carol), Headers: w.Auth(coretest.Alice), ExpectedStatus: 204, AfterTestFunc: checks(membershipRole(coretest.HouseA, coretest.Carol, ""), membershipRole(coretest.HouseC, coretest.Carol, "owner"), userExists(coretest.Carol))},
		{Name: "sole owner cannot leave", Method: http.MethodDelete, URL: memberURL(coretest.HouseA, coretest.Alice), Headers: w.Auth(coretest.Alice), ExpectedStatus: 400, ExpectedContent: []string{"único propietario"}, AfterTestFunc: membershipRole(coretest.HouseA, coretest.Alice, "owner")},
		{Name: "admin removes someone from their last house", Method: http.MethodDelete, URL: memberURL(coretest.HouseB, coretest.Bob), Headers: w.Auth(coretest.Admin), ExpectedStatus: 204, AfterTestFunc: checks(membershipRole(coretest.HouseB, coretest.Bob, ""), userExists(coretest.Bob))},
		{Name: "admin may leave a house without owner", Method: http.MethodDelete, URL: memberURL(coretest.HouseA, coretest.Alice), Headers: w.Auth(coretest.Admin), ExpectedStatus: 204, AfterTestFunc: checks(membershipRole(coretest.HouseA, coretest.Alice, ""), userExists(coretest.Alice))},
	})
}

func TestOwnerLeavesWhenAnotherOwnerExists(t *testing.T) {
	w := coretest.NewWorld(t, func(app core.App) error {
		m, err := app.FindRecordById("memberships", coretest.MembershipCarolA)
		if err != nil {
			return err
		}
		m.Set("role", "owner")
		return app.Save(m)
	})
	run(t, w, []tests.ApiScenario{
		{Name: "co-owner leaves", Method: http.MethodDelete, URL: memberURL(coretest.HouseA, coretest.Alice), Headers: w.Auth(coretest.Alice), ExpectedStatus: 204, AfterTestFunc: checks(membershipRole(coretest.HouseA, coretest.Alice, ""), membershipRole(coretest.HouseA, coretest.Carol, "owner"))},
		{Name: "owner cannot remove another owner", Method: http.MethodDelete, URL: memberURL(coretest.HouseA, coretest.Carol), Headers: w.Auth(coretest.Alice), ExpectedStatus: 403, ExpectedContent: []string{"Solo el administrador puede quitar a un owner"}, AfterTestFunc: membershipRole(coretest.HouseA, coretest.Carol, "owner")},
		{Name: "admin removes an owner", Method: http.MethodDelete, URL: memberURL(coretest.HouseA, coretest.Carol), Headers: w.Auth(coretest.Admin), ExpectedStatus: 204, AfterTestFunc: membershipRole(coretest.HouseA, coretest.Carol, "")},
	})
}

func TestSetMemberRole(t *testing.T) {
	w := coretest.NewWorld(t, nil)
	owner := func() *strings.Reader { return coretest.Body(t, map[string]any{"role": "owner"}) }
	still := membershipRole(coretest.HouseA, coretest.Carol, "member")
	run(t, w, []tests.ApiScenario{
		{Name: "anonymous", Method: http.MethodPatch, URL: roleURL(coretest.HouseA, coretest.Carol), Body: owner(), ExpectedStatus: 401, ExpectedContent: []string{`"data":{}`}, AfterTestFunc: still},
		{Name: "owner of the house", Method: http.MethodPatch, URL: roleURL(coretest.HouseA, coretest.Carol), Body: owner(), Headers: w.Auth(coretest.Alice), ExpectedStatus: 403, ExpectedContent: []string{`"data":{}`}, AfterTestFunc: still},
		{Name: "member promoting themselves", Method: http.MethodPatch, URL: roleURL(coretest.HouseA, coretest.Carol), Body: owner(), Headers: w.Auth(coretest.Carol), ExpectedStatus: 403, ExpectedContent: []string{`"data":{}`}, AfterTestFunc: still},
		{Name: "owner of another house", Method: http.MethodPatch, URL: roleURL(coretest.HouseA, coretest.Carol), Body: owner(), Headers: w.Auth(coretest.Bob), ExpectedStatus: 403, ExpectedContent: []string{`"data":{}`}, AfterTestFunc: still},
		{Name: "admin: invalid role", Method: http.MethodPatch, URL: roleURL(coretest.HouseA, coretest.Carol), Body: coretest.Body(t, map[string]any{"role": "admin"}), Headers: w.Auth(coretest.Admin), ExpectedStatus: 400, ExpectedContent: []string{"rol"}, AfterTestFunc: still},
		{Name: "admin: not a member", Method: http.MethodPatch, URL: roleURL(coretest.HouseA, coretest.Bob), Body: owner(), Headers: w.Auth(coretest.Admin), ExpectedStatus: 404, ExpectedContent: []string{"no es miembro"}, AfterTestFunc: countIs("memberships", 4)},
		{Name: "admin: missing house", Method: http.MethodPatch, URL: roleURL(noHouse, coretest.Carol), Body: owner(), Headers: w.Auth(coretest.Admin), ExpectedStatus: 404, ExpectedContent: []string{`"data":{}`}},
		{Name: "admin promotes", Method: http.MethodPatch, URL: roleURL(coretest.HouseA, coretest.Carol), Body: owner(), Headers: w.Auth(coretest.Admin), ExpectedStatus: 200, ExpectedContent: []string{`"role":"owner"`}, AfterTestFunc: membershipRole(coretest.HouseA, coretest.Carol, "owner")},
		// IDOR: Bob exists (owner of B) but Alice may not touch roles at all.
		{Name: "owner on a user of another house", Method: http.MethodPatch, URL: roleURL(coretest.HouseA, coretest.Bob), Body: owner(), Headers: w.Auth(coretest.Alice), ExpectedStatus: 403, ExpectedContent: []string{`"data":{}`}, AfterTestFunc: checks(membershipRole(coretest.HouseB, coretest.Bob, "owner"), countIs("memberships", 4))},
		{Name: "owner on another house's member", Method: http.MethodPatch, URL: roleURL(coretest.HouseB, coretest.Bob), Body: coretest.Body(t, map[string]any{"role": "member"}), Headers: w.Auth(coretest.Alice), ExpectedStatus: 403, ExpectedContent: []string{`"data":{}`}, AfterTestFunc: membershipRole(coretest.HouseB, coretest.Bob, "owner")},
		{Name: "admin demotes the sole owner", Method: http.MethodPatch, URL: roleURL(coretest.HouseA, coretest.Alice), Body: coretest.Body(t, map[string]any{"role": "member"}), Headers: w.Auth(coretest.Admin), ExpectedStatus: 200, ExpectedContent: []string{`"role":"member"`}, AfterTestFunc: membershipRole(coretest.HouseA, coretest.Alice, "member")},
	})
}
