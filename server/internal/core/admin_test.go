package core_test

import (
	"encoding/json"
	"net/http"
	"slices"
	"testing"

	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tests"

	"github.com/raultrujillo27/home-hub/server/internal/core/coretest"
)

const (
	adminHouseholdsURL = "/api/hub/admin/households"
	adminUsersURL      = "/api/hub/admin/users"

	// houseEmpty sorts first ("aaa…" < "house…", case-insensitive) and has no members.
	houseEmpty = "houseempty00000"
)

// sensitive are user fields that the admin lists must never return.
var sensitive = []string{`"tokenKey"`, `"password"`, `"passwordHash"`, `"birthday"`, `"allergies"`, `"dislikes"`, `"platform_role"`, `"verified"`, `"emailVisibility"`, "never-leak"}

func newAdminWorld(t *testing.T) (*coretest.World, string) {
	t.Helper()
	var suToken string
	w := coretest.NewWorld(t, func(app core.App) error {
		coretest.Save(t, app, "households", houseEmpty, map[string]any{"name": "AAA vacía", "timezone": "Europe/Madrid", "currency": "EUR"})
		alice, err := app.FindRecordById("users", coretest.Alice)
		if err != nil {
			return err
		}
		alice.Set("birthday", "1990-01-01 00:00:00.000Z")
		alice.Set("allergies", []string{"never-leak"})
		alice.Set("dislikes", []string{"never-leak"})
		if err := app.Save(alice); err != nil {
			return err
		}
		m, err := app.FindRecordById("memberships", coretest.MembershipCarolA)
		if err != nil {
			return err
		}
		m.Set("nickname", "Caro")
		if err := app.Save(m); err != nil {
			return err
		}
		su, err := hubcoreSuperuser(app)
		if err != nil {
			return err
		}
		suToken, err = su.NewAuthToken()
		return err
	})
	return w, suToken
}

func noStore(t testing.TB, _ *tests.TestApp, res *http.Response) {
	t.Helper()
	if got := res.Header.Get("Cache-Control"); got != "no-store" {
		t.Fatalf("Cache-Control = %q, want no-store", got)
	}
}

func TestAdminListsPermissions(t *testing.T) {
	w, suToken := newAdminWorld(t)
	var scenarios []tests.ApiScenario
	for _, url := range []string{adminHouseholdsURL, adminUsersURL} {
		scenarios = append(scenarios,
			tests.ApiScenario{Name: url + " anonymous", Method: http.MethodGet, URL: url, ExpectedStatus: 401, ExpectedContent: []string{`"data":{}`}, NotExpectedContent: []string{"@example.test"}},
			tests.ApiScenario{Name: url + " superuser token", Method: http.MethodGet, URL: url, Headers: map[string]string{"Authorization": suToken}, ExpectedStatus: 401, ExpectedContent: []string{`"data":{}`}, NotExpectedContent: []string{"@example.test"}},
			tests.ApiScenario{Name: url + " owner (not admin)", Method: http.MethodGet, URL: url, Headers: w.Auth(coretest.Alice), ExpectedStatus: 403, ExpectedContent: []string{"Solo el admin de plataforma"}, NotExpectedContent: []string{"@example.test"}},
			tests.ApiScenario{Name: url + " member (not admin)", Method: http.MethodGet, URL: url, Headers: w.Auth(coretest.Carol), ExpectedStatus: 403, ExpectedContent: []string{"Solo el admin de plataforma"}, NotExpectedContent: []string{"@example.test"}},
		)
	}
	run(t, w, scenarios)
}

type adminMember struct {
	UserID   string `json:"userId"`
	Name     string `json:"name"`
	Email    string `json:"email"`
	Role     string `json:"role"`
	Nickname string `json:"nickname"`
}

type adminHousehold struct {
	ID       string        `json:"id"`
	Name     string        `json:"name"`
	Icon     string        `json:"icon"`
	Timezone string        `json:"timezone"`
	Currency string        `json:"currency"`
	Created  string        `json:"created"`
	Members  []adminMember `json:"members"`
}

func TestAdminListHouseholds(t *testing.T) {
	w, _ := newAdminWorld(t)
	run(t, w, []tests.ApiScenario{{
		Name: "admin", Method: http.MethodGet, URL: adminHouseholdsURL, Headers: w.Auth(coretest.Admin), ExpectedStatus: 200,
		ExpectedContent:    []string{`"members":[]`},
		NotExpectedContent: sensitive,
		AfterTestFunc: func(t testing.TB, app *tests.TestApp, res *http.Response) {
			noStore(t, app, res)
			var got []adminHousehold
			if err := json.Unmarshal([]byte(readBody(t, res)), &got); err != nil {
				t.Fatal(err)
			}
			ids := make([]string, 0, len(got))
			for _, h := range got {
				ids = append(ids, h.ID)
			}
			if want := []string{houseEmpty, coretest.HouseA, coretest.HouseB, coretest.HouseC}; !slices.Equal(ids, want) {
				t.Fatalf("households = %v, want %v (sorted by name)", ids, want)
			}
			if got[0].Members == nil || len(got[0].Members) != 0 {
				t.Fatalf("empty household members = %v, want []", got[0].Members)
			}
			a := got[1]
			if a.Name != coretest.HouseA || a.Timezone != "Europe/Madrid" || a.Currency != "EUR" || a.Created == "" {
				t.Fatalf("household A = %+v", a)
			}
			members := map[string]adminMember{}
			for _, m := range a.Members {
				members[m.UserID] = m
			}
			if len(members) != 2 {
				t.Fatalf("household A members = %+v, want Alice and Carol", a.Members)
			}
			if m := members[coretest.Alice]; m.Role != "owner" || m.Name != coretest.Alice || m.Email != coretest.Alice+"@example.test" {
				t.Fatalf("Alice in A = %+v", m)
			}
			if m := members[coretest.Carol]; m.Role != "member" || m.Nickname != "Caro" || m.Email != coretest.Carol+"@example.test" {
				t.Fatalf("Carol in A = %+v", m)
			}
			if b := got[2]; len(b.Members) != 1 || b.Members[0].UserID != coretest.Bob || b.Members[0].Role != "owner" {
				t.Fatalf("household B members = %+v", b.Members)
			}
		},
	}})
}

type adminUser struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Email      string `json:"email"`
	Created    string `json:"created"`
	Households []struct {
		ID   string `json:"id"`
		Name string `json:"name"`
		Role string `json:"role"`
	} `json:"households"`
}

func TestAdminListUsers(t *testing.T) {
	w, _ := newAdminWorld(t)
	run(t, w, []tests.ApiScenario{{
		Name: "admin", Method: http.MethodGet, URL: adminUsersURL, Headers: w.Auth(coretest.Admin), ExpectedStatus: 200,
		ExpectedContent:    []string{`"households":[]`},
		NotExpectedContent: append(sensitive, "root@example.test"),
		AfterTestFunc: func(t testing.TB, app *tests.TestApp, res *http.Response) {
			noStore(t, app, res)
			var got []adminUser
			if err := json.Unmarshal([]byte(readBody(t, res)), &got); err != nil {
				t.Fatal(err)
			}
			ids := make([]string, 0, len(got))
			for _, u := range got {
				ids = append(ids, u.ID)
			}
			if want := []string{coretest.Admin, coretest.Alice, coretest.Bob, coretest.Carol}; !slices.Equal(ids, want) {
				t.Fatalf("users = %v, want %v (sorted by name)", ids, want)
			}
			if adm := got[0]; adm.Households == nil || len(adm.Households) != 0 {
				t.Fatalf("admin households = %v, want []", adm.Households)
			}
			carol := got[3]
			if carol.Name != coretest.Carol || carol.Email != coretest.Carol+"@example.test" || carol.Created == "" {
				t.Fatalf("Carol = %+v", carol)
			}
			roles := map[string]string{}
			for _, h := range carol.Households {
				if h.Name != h.ID { // fixture households are named after their id
					t.Fatalf("household name = %q, want %q", h.Name, h.ID)
				}
				roles[h.ID] = h.Role
			}
			if len(roles) != 2 || roles[coretest.HouseA] != "member" || roles[coretest.HouseC] != "owner" {
				t.Fatalf("Carol households = %+v", carol.Households)
			}
		},
	}})
}
