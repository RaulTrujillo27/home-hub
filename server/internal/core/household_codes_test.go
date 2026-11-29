package core_test

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tests"
	"github.com/pocketbase/pocketbase/tools/logger"
	"github.com/pocketbase/pocketbase/tools/router"

	hubcore "github.com/raultrujillo27/home-hub/server/internal/core"
	"github.com/raultrujillo27/home-hub/server/internal/core/coretest"
)

const (
	codesURL    = "/api/hub/admin/household-codes"
	joinURL     = "/api/hub/join"
	invalidCode = "Código no válido"

	codeActive  = "codeactive00000"
	codeExpired = "codeexpired0000"
	codeRevoked = "coderevoked0000"
	codeUsed    = "codeused0000000"
)

// Plain values of the seeded codes; only their sha256 is stored.
var plainCodes = map[string]string{
	codeActive:  "plain-active-code-value-0000000000000000000",
	codeExpired: "plain-expired-code-value-000000000000000000",
	codeRevoked: "plain-revoked-code-value-000000000000000000",
	codeUsed:    "plain-used-code-value-000000000000000000000",
}

func codeURL(id string) string { return codesURL + "/" + id }

func hashCode(code string) string {
	sum := sha256.Sum256([]byte(code))
	return hex.EncodeToString(sum[:])
}

func newCodesWorld(t *testing.T) *coretest.World {
	t.Helper()
	return coretest.NewWorld(t, func(app core.App) error {
		now := time.Now().UTC()
		data := map[string]map[string]any{
			codeActive:  {"expires_at": now.Add(7 * 24 * time.Hour)},
			codeExpired: {"expires_at": now.Add(-time.Hour)},
			codeRevoked: {"expires_at": now.Add(7 * 24 * time.Hour), "revoked": true},
			codeUsed:    {"expires_at": now.Add(7 * 24 * time.Hour), "used_by": coretest.Alice, "used_at": now.Add(-time.Hour), "household": coretest.HouseA},
		}
		for id, d := range data {
			d["code_hash"] = hashCode(plainCodes[id])
			d["created_by"] = coretest.Admin
			coretest.Save(t, app, "household_codes", id, d)
		}
		return nil
	})
}

func joinBody(t testing.TB, code, email, name string) *strings.Reader {
	return coretest.Body(t, joinData(code, email, name))
}

func joinData(code, email, name string) map[string]any {
	return map[string]any{
		"code": code, "email": email, "name": name,
		"household": map[string]any{"name": "Casa Join", "icon": "🏡", "timezone": "Europe/Madrid", "currency": "eur"},
	}
}

func codeRecord(t testing.TB, app core.App, id string) *core.Record {
	t.Helper()
	r, err := app.FindRecordById("household_codes", id)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func codeUnused(id string) func(testing.TB, *tests.TestApp, *http.Response) {
	return func(t testing.TB, app *tests.TestApp, _ *http.Response) {
		t.Helper()
		r := codeRecord(t, app, id)
		if r.GetString("used_at") != "" || r.GetString("used_by") != "" || r.GetString("household") != "" {
			t.Fatalf("code %s marked as used: %v", id, r.FieldsData())
		}
	}
}

// unchangedJoin checks that a rejected join created nothing.
var unchangedJoin = checks(countIs("users", 4), countIs("households", 3), countIs("memberships", 4), codeUnused(codeActive))

func TestHouseholdCodeAdminOnly(t *testing.T) {
	w := newCodesWorld(t)
	same := checks(countIs("household_codes", 4), func(t testing.TB, app *tests.TestApp, _ *http.Response) {
		if codeRecord(t, app, codeActive).GetBool("revoked") {
			t.Fatal("code revoked by a non admin")
		}
	})
	var scenarios []tests.ApiScenario
	for _, who := range []struct {
		name    string
		headers map[string]string
		status  int
	}{{"anonymous", nil, 401}, {"owner", w.Auth(coretest.Alice), 403}, {"member", w.Auth(coretest.Carol), 403}} {
		scenarios = append(scenarios,
			tests.ApiScenario{Name: who.name + " creates", Method: http.MethodPost, URL: codesURL, Body: coretest.Body(t, map[string]any{}), Headers: who.headers, ExpectedStatus: who.status, ExpectedContent: []string{`"data":{}`}, NotExpectedContent: []string{`"code"`}, AfterTestFunc: same},
			tests.ApiScenario{Name: who.name + " lists", Method: http.MethodGet, URL: codesURL, Headers: who.headers, ExpectedStatus: who.status, ExpectedContent: []string{`"data":{}`}, NotExpectedContent: []string{codeActive}},
			tests.ApiScenario{Name: who.name + " revokes", Method: http.MethodDelete, URL: codeURL(codeActive), Headers: who.headers, ExpectedStatus: who.status, ExpectedContent: []string{`"data":{}`}, AfterTestFunc: same},
		)
	}
	// The generic collection API stays closed for everyone (rules are null).
	scenarios = append(scenarios,
		tests.ApiScenario{Name: "collection API list (admin user)", Method: http.MethodGet, URL: "/api/collections/household_codes/records", Headers: w.Auth(coretest.Admin), ExpectedStatus: 403, NotExpectedContent: []string{codeActive}},
		tests.ApiScenario{Name: "collection API create (admin user)", Method: http.MethodPost, URL: "/api/collections/household_codes/records", Body: coretest.Body(t, map[string]any{"code_hash": "x", "created_by": coretest.Admin, "expires_at": "2099-01-01 00:00:00.000Z"}), Headers: w.Auth(coretest.Admin), ExpectedStatus: 403, ExpectedContent: []string{`"data":{}`}, AfterTestFunc: same},
	)
	run(t, w, scenarios)
}

func TestCreateHouseholdCode(t *testing.T) {
	t.Setenv("HUB_PUBLIC_URL", publicURL+"/")
	w := newCodesWorld(t)
	created := func(days int) func(testing.TB, *tests.TestApp, *http.Response) {
		return func(t testing.TB, app *tests.TestApp, res *http.Response) {
			t.Helper()
			var out struct {
				ID, Code, Link, ExpiresAt string
			}
			body := readBody(t, res)
			if err := json.Unmarshal([]byte(body), &out); err != nil {
				t.Fatal(err)
			}
			if raw, err := base64.RawURLEncoding.DecodeString(out.Code); err != nil || len(raw) != 32 {
				t.Fatalf("code is not 32 random bytes in base64url: %q (%v)", out.Code, err)
			}
			if out.Link != publicURL+"/join#"+out.Code {
				t.Fatalf("link = %q", out.Link)
			}
			r := codeRecord(t, app, out.ID)
			if r.GetString("code_hash") != hashCode(out.Code) {
				t.Fatal("stored hash is not sha256(code)")
			}
			for k, v := range r.FieldsData() {
				if strings.Contains(fmt.Sprint(v), out.Code) {
					t.Fatalf("plain code stored in field %s", k)
				}
			}
			if r.GetString("created_by") != coretest.Admin || r.GetBool("revoked") || r.GetString("used_at") != "" {
				t.Fatalf("unexpected row: %v", r.FieldsData())
			}
			want := time.Now().Add(time.Duration(days) * 24 * time.Hour)
			if d := r.GetDateTime("expires_at").Time().Sub(want); d > time.Minute || d < -time.Minute {
				t.Fatalf("expires_at = %v, want ~%v", r.GetDateTime("expires_at"), want)
			}
		}
	}
	unchanged := countIs("household_codes", 4)
	admin := w.Auth(coretest.Admin)
	run(t, w, []tests.ApiScenario{
		{Name: "default 14 days", Method: http.MethodPost, URL: codesURL, Body: coretest.Body(t, map[string]any{}), Headers: admin, ExpectedStatus: 200, ExpectedContent: []string{`"code":"`, `"link":"` + publicURL + `/join#`}, NotExpectedContent: []string{"code_hash"}, AfterTestFunc: checks(countIs("household_codes", 5), created(14))},
		{Name: "empty body", Method: http.MethodPost, URL: codesURL, Headers: admin, ExpectedStatus: 200, ExpectedContent: []string{`"code":"`}, AfterTestFunc: created(14)},
		{Name: "30 days", Method: http.MethodPost, URL: codesURL, Body: coretest.Body(t, map[string]any{"expiresInDays": 30}), Headers: admin, ExpectedStatus: 200, ExpectedContent: []string{`"code":"`}, AfterTestFunc: created(30)},
		{Name: "90 days", Method: http.MethodPost, URL: codesURL, Body: coretest.Body(t, map[string]any{"expiresInDays": 90}), Headers: admin, ExpectedStatus: 200, ExpectedContent: []string{`"code":"`}, AfterTestFunc: created(90)},
		{Name: "0 days", Method: http.MethodPost, URL: codesURL, Body: coretest.Body(t, map[string]any{"expiresInDays": 0}), Headers: admin, ExpectedStatus: 400, ExpectedContent: []string{"caducidad"}, AfterTestFunc: unchanged},
		{Name: "91 days", Method: http.MethodPost, URL: codesURL, Body: coretest.Body(t, map[string]any{"expiresInDays": 91}), Headers: admin, ExpectedStatus: 400, ExpectedContent: []string{"caducidad"}, AfterTestFunc: unchanged},
		{Name: "negative", Method: http.MethodPost, URL: codesURL, Body: coretest.Body(t, map[string]any{"expiresInDays": -1}), Headers: admin, ExpectedStatus: 400, ExpectedContent: []string{"caducidad"}, AfterTestFunc: unchanged},
	})
}

func TestListHouseholdCodes(t *testing.T) {
	w := newCodesWorld(t)
	factory := sharedApp(t, w)
	var plain string
	hidden := []string{"code_hash"}
	for _, p := range plainCodes {
		hidden = append(hidden, p, hashCode(p))
	}
	run(t, w, []tests.ApiScenario{
		{
			Name: "create", Method: http.MethodPost, URL: codesURL, Headers: w.Auth(coretest.Admin), ExpectedStatus: 200, ExpectedContent: []string{`"code":"`}, TestAppFactory: factory,
			AfterTestFunc: func(t testing.TB, _ *tests.TestApp, res *http.Response) {
				var out struct{ Code string }
				if err := json.Unmarshal([]byte(readBody(t, res)), &out); err != nil || out.Code == "" {
					t.Fatalf("no code in response: %v", err)
				}
				plain = out.Code
			},
		},
	})
	run(t, w, []tests.ApiScenario{{
		Name: "list", Method: http.MethodGet, URL: codesURL, Headers: w.Auth(coretest.Admin), ExpectedStatus: 200, TestAppFactory: factory,
		ExpectedContent: []string{
			`"id":"` + codeActive + `"`, `"id":"` + codeExpired + `"`, `"id":"` + codeRevoked + `"`, `"id":"` + codeUsed + `"`,
			`"status":"active"`, `"status":"expired"`, `"status":"revoked"`, `"status":"used"`,
			`"created_by":"` + coretest.Admin + `"`, `"used_by":"` + coretest.Alice + `"`, `"household":"` + coretest.HouseA + `"`, `"expires_at":"`, `"used_at":"`,
		},
		NotExpectedContent: append(hidden, plain, hashCode(plain)),
	}})
}

func TestRevokeHouseholdCode(t *testing.T) {
	w := newCodesWorld(t)
	factory := sharedApp(t, w)
	admin := w.Auth(coretest.Admin)
	revoked := func(t testing.TB, app *tests.TestApp, _ *http.Response) {
		t.Helper()
		if !codeRecord(t, app, codeActive).GetBool("revoked") {
			t.Fatal("code not revoked")
		}
	}
	run(t, w, []tests.ApiScenario{
		{Name: "revoke", Method: http.MethodDelete, URL: codeURL(codeActive), Headers: admin, ExpectedStatus: 204, TestAppFactory: factory, AfterTestFunc: revoked},
		{Name: "revoke again (idempotent)", Method: http.MethodDelete, URL: codeURL(codeActive), Headers: admin, ExpectedStatus: 204, TestAppFactory: factory, AfterTestFunc: revoked},
		{Name: "revoked code cannot be redeemed", Method: http.MethodPost, URL: joinURL, Body: joinBody(t, plainCodes[codeActive], "nueva@example.test", "Nueva"), ExpectedStatus: 400, ExpectedContent: []string{invalidCode}, TestAppFactory: factory, AfterTestFunc: checks(countIs("users", 4), countIs("households", 3))},
		{Name: "unknown code", Method: http.MethodDelete, URL: codeURL("nocode000000000"), Headers: admin, ExpectedStatus: 404, ExpectedContent: []string{`"data":{}`}, TestAppFactory: factory},
	})
}

func TestJoinNewUser(t *testing.T) {
	w := newCodesWorld(t)
	factory := sharedApp(t, w)
	run(t, w, []tests.ApiScenario{
		{
			Name: "join", Method: http.MethodPost, URL: joinURL, TestAppFactory: factory,
			Body:           joinBody(t, "  "+plainCodes[codeActive]+" ", "  Nueva@Example.TEST ", " Nueva "),
			ExpectedStatus: 200, ExpectedContent: []string{`"ok":true`}, NotExpectedContent: []string{`"token"`, "nueva@example.test", "Nueva", `"record"`},
			AfterTestFunc: checks(countIs("users", 5), countIs("households", 4), countIs("memberships", 5), noMail,
				func(t testing.TB, app *tests.TestApp, _ *http.Response) {
					u, err := app.FindAuthRecordByEmail("users", "nueva@example.test")
					if err != nil {
						t.Fatal(err)
					}
					if u.GetString("name") != "Nueva" || u.GetString("platform_role") != "user" {
						t.Fatalf("unexpected user: %v", u.FieldsData())
					}
					c := codeRecord(t, app, codeActive)
					if c.GetString("used_by") != u.Id || c.GetDateTime("used_at").IsZero() || c.GetString("household") == "" {
						t.Fatalf("code not marked as used: %v", c.FieldsData())
					}
					h, err := app.FindRecordById("households", c.GetString("household"))
					if err != nil {
						t.Fatal(err)
					}
					if h.GetString("name") != "Casa Join" || h.GetString("timezone") != "Europe/Madrid" || h.GetString("currency") != "EUR" || h.GetString("created_by") != u.Id {
						t.Fatalf("unexpected household: %v", h.FieldsData())
					}
					membershipRole(h.Id, u.Id, "owner")(t, app, nil)
				}),
		},
		{Name: "code is single use", Method: http.MethodPost, URL: joinURL, TestAppFactory: factory, Body: joinBody(t, plainCodes[codeActive], "otra@example.test", "Otra"), ExpectedStatus: 400, ExpectedContent: []string{invalidCode}, AfterTestFunc: countIs("households", 4)},
		{Name: "no password login", Method: http.MethodPost, URL: "/api/collections/users/auth-with-password", TestAppFactory: factory, Body: coretest.Body(t, map[string]any{"identity": "nueva@example.test", "password": ""}), ExpectedStatus: 403, NotExpectedContent: []string{`"token"`}},
	})
}

func TestJoinExistingUser(t *testing.T) {
	w := newCodesWorld(t)
	bodies := map[string]string{}
	keep := func(name string) func(testing.TB, *tests.TestApp, *http.Response) {
		return func(t testing.TB, _ *tests.TestApp, res *http.Response) { bodies[name] = readBody(t, res) }
	}
	run(t, w, []tests.ApiScenario{
		{Name: "new email", Method: http.MethodPost, URL: joinURL, Body: joinBody(t, plainCodes[codeActive], "nueva@example.test", "Nueva"), ExpectedStatus: 200, ExpectedContent: []string{`"ok":true`}, AfterTestFunc: keep("new")},
		{
			Name: "existing email (mixed case) keeps the account", Method: http.MethodPost, URL: joinURL,
			Body: joinBody(t, plainCodes[codeActive], " "+strings.ToUpper(coretest.Bob)+"@Example.Test", "Otro nombre"), ExpectedStatus: 200, ExpectedContent: []string{`"ok":true`},
			AfterTestFunc: checks(keep("existing"), countIs("users", 4), countIs("households", 4), membershipRole(coretest.HouseB, coretest.Bob, "owner"),
				func(t testing.TB, app *tests.TestApp, _ *http.Response) {
					u, err := app.FindRecordById("users", coretest.Bob)
					if err != nil {
						t.Fatal(err)
					}
					if u.GetString("name") != coretest.Bob {
						t.Fatalf("existing name overwritten: %q", u.GetString("name"))
					}
					c := codeRecord(t, app, codeActive)
					if c.GetString("used_by") != coretest.Bob {
						t.Fatalf("used_by = %q", c.GetString("used_by"))
					}
					membershipRole(c.GetString("household"), coretest.Bob, "owner")(t, app, nil)
				}),
		},
		{
			Name: "admin email keeps platform_role", Method: http.MethodPost, URL: joinURL,
			Body: joinBody(t, plainCodes[codeActive], coretest.Admin+"@example.test", "Admin"), ExpectedStatus: 200, ExpectedContent: []string{`"ok":true`},
			AfterTestFunc: func(t testing.TB, app *tests.TestApp, _ *http.Response) {
				u, err := app.FindRecordById("users", coretest.Admin)
				if err != nil {
					t.Fatal(err)
				}
				if u.GetString("platform_role") != "admin" {
					t.Fatalf("platform_role = %q", u.GetString("platform_role"))
				}
				membershipRole(codeRecord(t, app, codeActive).GetString("household"), coretest.Admin, "owner")(t, app, nil)
			},
		},
	})
	if bodies["new"] == "" || bodies["new"] != bodies["existing"] {
		t.Fatalf("responses differ: new=%q existing=%q", bodies["new"], bodies["existing"])
	}
}

func TestJoinInvalidCode(t *testing.T) {
	w := newCodesWorld(t)
	bodies := map[string]string{}
	var scenarios []tests.ApiScenario
	for name, code := range map[string]string{
		"expired": plainCodes[codeExpired], "revoked": plainCodes[codeRevoked], "used": plainCodes[codeUsed],
		"unknown": "this-code-does-not-exist-000000000000000000", "empty": "", "hash instead of code": hashCode(plainCodes[codeActive]),
	} {
		scenarios = append(scenarios, tests.ApiScenario{
			Name: name, Method: http.MethodPost, URL: joinURL, Body: joinBody(t, code, "nueva@example.test", "Nueva"),
			ExpectedStatus: 400, ExpectedContent: []string{invalidCode},
			AfterTestFunc: checks(unchangedJoin, func(t testing.TB, app *tests.TestApp, res *http.Response) {
				bodies[name] = readBody(t, res)
				if c := codeRecord(t, app, codeUsed); c.GetString("used_by") != coretest.Alice || c.GetString("household") != coretest.HouseA {
					t.Fatalf("used code changed: %v", c.FieldsData())
				}
			}),
		})
	}
	run(t, w, scenarios)
	var first string
	for name, b := range bodies {
		if first == "" {
			first = b
		}
		if b != first {
			t.Fatalf("%s body differs: %q vs %q", name, b, first)
		}
	}
	if len(bodies) != 6 {
		t.Fatalf("got %d bodies", len(bodies))
	}
}

func TestJoinValidation(t *testing.T) {
	w := newCodesWorld(t)
	with := func(mod func(d map[string]any)) *strings.Reader {
		d := joinData(plainCodes[codeActive], "nueva@example.test", "Nueva")
		mod(d)
		return coretest.Body(t, d)
	}
	house := func(k, v string) func(map[string]any) {
		return func(d map[string]any) { d["household"].(map[string]any)[k] = v }
	}
	run(t, w, []tests.ApiScenario{
		{Name: "bad email", Method: http.MethodPost, URL: joinURL, Body: with(func(d map[string]any) { d["email"] = "no-es-email" }), ExpectedStatus: 400, ExpectedContent: []string{"email"}, AfterTestFunc: unchangedJoin},
		{Name: "empty name", Method: http.MethodPost, URL: joinURL, Body: with(func(d map[string]any) { d["name"] = " " }), ExpectedStatus: 400, ExpectedContent: []string{"nombre"}, AfterTestFunc: unchangedJoin},
		{Name: "empty name for an existing email", Method: http.MethodPost, URL: joinURL, Body: with(func(d map[string]any) { d["email"], d["name"] = coretest.Bob+"@example.test", "" }), ExpectedStatus: 400, ExpectedContent: []string{"nombre"}, AfterTestFunc: unchangedJoin},
		{Name: "bad timezone", Method: http.MethodPost, URL: joinURL, Body: with(house("timezone", "Mars/Olympus")), ExpectedStatus: 400, ExpectedContent: []string{"zona horaria"}, AfterTestFunc: unchangedJoin},
		{Name: "bad currency", Method: http.MethodPost, URL: joinURL, Body: with(house("currency", "XYZ")), ExpectedStatus: 400, ExpectedContent: []string{"moneda"}, AfterTestFunc: unchangedJoin},
		{Name: "empty household name", Method: http.MethodPost, URL: joinURL, Body: with(house("name", "")), ExpectedStatus: 400, ExpectedContent: []string{"nombre"}, AfterTestFunc: unchangedJoin},
		{Name: "household name with control characters", Method: http.MethodPost, URL: joinURL, Body: with(house("name", "Casa\r\nX")), ExpectedStatus: 400, ExpectedContent: []string{"nombre"}, AfterTestFunc: unchangedJoin},
		{Name: "malformed body", Method: http.MethodPost, URL: joinURL, Body: strings.NewReader(`{"code":`), ExpectedStatus: 400, ExpectedContent: []string{`"data":{}`}, AfterTestFunc: unchangedJoin},
	})
}

func TestJoinIsTransactional(t *testing.T) {
	w := newCodesWorld(t)
	failOn := func(collection string) func(testing.TB, *tests.TestApp, *core.ServeEvent) {
		return func(_ testing.TB, app *tests.TestApp, _ *core.ServeEvent) {
			app.OnRecordCreate(collection).BindFunc(func(*core.RecordEvent) error { return errors.New("boom") })
		}
	}
	noOrphan := checks(unchangedJoin, func(t testing.TB, app *tests.TestApp, _ *http.Response) {
		if _, err := app.FindAuthRecordByEmail("users", "nueva@example.test"); err == nil {
			t.Fatal("orphan user left behind")
		}
	})
	run(t, w, []tests.ApiScenario{
		{Name: "household fails", Method: http.MethodPost, URL: joinURL, Body: joinBody(t, plainCodes[codeActive], "nueva@example.test", "Nueva"), BeforeTestFunc: failOn("households"), ExpectedStatus: 400, NotExpectedContent: []string{"boom"}, AfterTestFunc: noOrphan},
		{Name: "membership fails", Method: http.MethodPost, URL: joinURL, Body: joinBody(t, plainCodes[codeActive], "nueva@example.test", "Nueva"), BeforeTestFunc: failOn("memberships"), ExpectedStatus: 400, NotExpectedContent: []string{"boom"}, AfterTestFunc: noOrphan},
	})
}

func TestJoinConcurrent(t *testing.T) {
	w := newCodesWorld(t)
	app := w.App(t)
	defer app.Cleanup()
	const n = 8
	errs := make([]error, n)
	var wg sync.WaitGroup
	start := make(chan struct{})
	for i := range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			errs[i] = hubcore.Join(app, hubcore.JoinInput{
				Code: plainCodes[codeActive], Email: fmt.Sprintf("racer%d@example.test", i), Name: "Racer",
				Household: hubcore.HouseholdInput{Name: "Casa", Timezone: "UTC", Currency: "EUR"},
			})
		}()
	}
	close(start)
	wg.Wait()
	wins := 0
	for _, err := range errs {
		var apiErr *router.ApiError
		switch {
		case err == nil:
			wins++
		case errors.As(err, &apiErr) && apiErr.Status == 400 && strings.TrimSuffix(apiErr.Message, ".") == invalidCode:
		default:
			t.Fatalf("unexpected error: %v", err)
		}
	}
	if wins != 1 {
		t.Fatalf("winners = %d, want 1", wins)
	}
	for collection, want := range map[string]int{"users": 5, "households": 4, "memberships": 5} {
		if got, err := app.CountRecords(collection); err != nil || int(got) != want {
			t.Fatalf("%s = %d (%v), want %d", collection, got, err, want)
		}
	}
}

func TestJoinedOwnerManagesOnlyTheirHouse(t *testing.T) {
	w := newCodesWorld(t)
	factory := sharedApp(t, w)
	var token, house string
	run(t, w, []tests.ApiScenario{{
		Name: "join", Method: http.MethodPost, URL: joinURL, Body: joinBody(t, plainCodes[codeActive], "nueva@example.test", "Nueva"), ExpectedStatus: 200, ExpectedContent: []string{`"ok":true`}, TestAppFactory: factory,
		AfterTestFunc: func(t testing.TB, app *tests.TestApp, _ *http.Response) {
			u, err := app.FindAuthRecordByEmail("users", "nueva@example.test")
			if err != nil {
				t.Fatal(err)
			}
			if token, err = u.NewAuthToken(); err != nil {
				t.Fatal(err)
			}
			house = codeRecord(t, app, codeActive).GetString("household")
		},
	}})
	auth := map[string]string{"Authorization": token}
	api := "/api/collections/"
	run(t, w, []tests.ApiScenario{
		{Name: "lists only their house", Method: http.MethodGet, URL: api + "households/records", Headers: auth, ExpectedStatus: 200, ExpectedContent: []string{house, `"totalItems":1`}, NotExpectedContent: []string{coretest.HouseA, coretest.HouseB, coretest.HouseC}, TestAppFactory: factory},
		{Name: "cannot view A", Method: http.MethodGet, URL: api + "households/records/" + coretest.HouseA, Headers: auth, ExpectedStatus: 404, ExpectedContent: []string{`"data":{}`}, TestAppFactory: factory},
		{Name: "adds a member", Method: http.MethodPost, URL: membersURL(house), Body: coretest.Body(t, map[string]any{"email": "pareja@example.test", "name": "Pareja"}), Headers: auth, ExpectedStatus: 200, ExpectedContent: []string{`"role":"member"`}, TestAppFactory: factory},
		{Name: "cannot manage A", Method: http.MethodPost, URL: membersURL(coretest.HouseA), Body: coretest.Body(t, map[string]any{"email": "otra@example.test", "name": "Otra"}), Headers: auth, ExpectedStatus: 403, ExpectedContent: []string{notAllowed}, TestAppFactory: factory},
		{Name: "cannot list codes", Method: http.MethodGet, URL: codesURL, Headers: auth, ExpectedStatus: 403, ExpectedContent: []string{`"data":{}`}, TestAppFactory: factory},
	})
}

// flushLogs writes the queued logs to the auxiliary database and returns them.
func flushLogs(t testing.TB, app *tests.TestApp) []*core.Log {
	t.Helper()
	h, ok := app.Logger().Handler().(*logger.BatchHandler)
	if !ok {
		t.Fatalf("unexpected log handler %T", app.Logger().Handler())
	}
	if err := h.WriteAll(context.WithValue(context.Background(), logger.BlockKey, true)); err != nil {
		t.Fatal(err)
	}
	var logs []*core.Log
	if err := app.AuxModelQuery(&core.Log{}).All(&logs); err != nil {
		t.Fatal(err)
	}
	return logs
}

func TestHouseholdCodeNeverLogged(t *testing.T) {
	t.Setenv("HUB_PUBLIC_URL", publicURL)
	w := newCodesWorld(t)
	factory := sharedApp(t, w)
	var plain string
	run(t, w, []tests.ApiScenario{{
		Name: "create", Method: http.MethodPost, URL: codesURL, Headers: w.Auth(coretest.Admin), ExpectedStatus: 200, ExpectedContent: []string{`"link":"` + publicURL + `/join#`}, TestAppFactory: factory,
		// tests.NewTestApp disables log retention; enable it to inspect _logs.
		BeforeTestFunc: func(_ testing.TB, app *tests.TestApp, _ *core.ServeEvent) { app.Settings().Logs.MaxDays = 5 },
		AfterTestFunc: func(t testing.TB, _ *tests.TestApp, res *http.Response) {
			var out struct{ Code, Link string }
			if err := json.Unmarshal([]byte(readBody(t, res)), &out); err != nil || out.Code == "" {
				t.Fatalf("no code in response: %v", err)
			}
			if strings.Contains(strings.SplitN(out.Link, "#", 2)[0], out.Code) {
				t.Fatalf("code outside the URL fragment: %q", out.Link)
			}
			plain = out.Code
		},
	}})
	headers := map[string]string{"Referer": publicURL + "/join"}
	run(t, w, []tests.ApiScenario{
		{Name: "join", Method: http.MethodPost, URL: joinURL, Body: joinBody(t, plain, "nueva@example.test", "Nueva"), Headers: headers, ExpectedStatus: 200, ExpectedContent: []string{`"ok":true`}, TestAppFactory: factory},
		{Name: "join again (logged error)", Method: http.MethodPost, URL: joinURL, Body: joinBody(t, plain, "otra@example.test", "Otra"), Headers: headers, ExpectedStatus: 400, ExpectedContent: []string{invalidCode}, TestAppFactory: factory},
		{
			Name: "list", Method: http.MethodGet, URL: codesURL, Headers: w.Auth(coretest.Admin), ExpectedStatus: 200, ExpectedContent: []string{`"status":"used"`}, TestAppFactory: factory,
			AfterTestFunc: func(t testing.TB, app *tests.TestApp, _ *http.Response) {
				logs := flushLogs(t, app)
				joins := 0
				for _, l := range logs {
					b, err := json.Marshal(l)
					if err != nil {
						t.Fatal(err)
					}
					s := string(b)
					if strings.Contains(s, plain) || strings.Contains(s, hashCode(plain)) {
						t.Fatalf("code found in _logs: %s", l.Message)
					}
					if strings.Contains(s, joinURL) {
						joins++
					}
				}
				if joins < 2 {
					t.Fatalf("expected the join requests in _logs, got %d of %d logs", joins, len(logs))
				}
			},
		},
	})
}

// TestJoinRecordsHouseholdCreated covers #54: redeeming a code leaves a core
// "Ha creado la casa" event in the new household, by its new owner.
func TestJoinRecordsHouseholdCreated(t *testing.T) {
	w := newCodesWorld(t)
	run(t, w, []tests.ApiScenario{
		{Name: "invalid code records nothing", Method: http.MethodPost, URL: joinURL, Body: joinBody(t, plainCodes[codeUsed], "nueva@example.test", "Nueva"), ExpectedStatus: 400,
			ExpectedContent: []string{invalidCode}, AfterTestFunc: countIs("activity", 0)},
		{Name: "join records household_created", Method: http.MethodPost, URL: joinURL, Body: joinBody(t, plainCodes[codeActive], "nueva@example.test", "Nueva"), ExpectedStatus: 200,
			ExpectedContent: []string{`"ok":true`},
			AfterTestFunc: func(t testing.TB, app *tests.TestApp, _ *http.Response) {
				u, err := app.FindAuthRecordByEmail("users", "nueva@example.test")
				if err != nil {
					t.Fatal(err)
				}
				house := codeRecord(t, app, codeActive).GetString("household")
				rows, err := app.FindAllRecords("activity")
				if err != nil {
					t.Fatal(err)
				}
				if len(rows) != 1 {
					t.Fatalf("activity events = %d, want 1", len(rows))
				}
				r := rows[0]
				if house == "" || r.GetString("household") != house || r.GetString("actor") != u.Id || r.GetString("module_id") != "" ||
					r.GetString("action") != "household_created" || r.GetString("ref_collection") != "households" ||
					r.GetString("ref_id") != house || r.GetString("summary") != "Ha creado la casa" {
					t.Fatalf("unexpected event %v", r.FieldsData())
				}
			}},
	})
}
