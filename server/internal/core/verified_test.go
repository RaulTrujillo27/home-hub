package core_test

import (
	"encoding/json"
	"net/http"
	"regexp"
	"strings"
	"testing"

	"github.com/pocketbase/pocketbase/tests"

	hubcore "github.com/raultrujillo27/home-hub/server/internal/core"
	"github.com/raultrujillo27/home-hub/server/internal/core/coretest"
)

// TestNewAccountsVerified covers #38: every account the backend creates
// (NewUser is the only constructor: add member, /api/hub/join, admin) is
// born verified, so PocketBase's first OTP login does not rotate tokenKey.
func TestNewAccountsVerified(t *testing.T) {
	app := newBaseApp(t)
	u, err := hubcore.NewUser(app, "nueva@example.test", "Nueva")
	if err != nil {
		t.Fatal(err)
	}
	if !u.Verified() {
		t.Error("NewUser: account not verified")
	}
	if err := hubcore.EnsureAdmin(app, "jefa@example.test", "Jefa"); err != nil {
		t.Fatal(err)
	}
	admin, err := app.FindAuthRecordByEmail("users", "jefa@example.test")
	if err != nil {
		t.Fatal(err)
	}
	if !admin.Verified() {
		t.Error("EnsureAdmin: account not verified")
	}
}

// TestAccessLinkSessionSurvivesFirstOTPLogin covers #38 end to end: a person
// added by email enters with an emergency link, then logs in by code on
// another device; the link session must stay valid.
func TestAccessLinkSessionSurvivesFirstOTPLogin(t *testing.T) {
	w := coretest.NewWorld(t, nil)
	factory := sharedApp(t, w)
	t.Setenv("HUB_PUBLIC_URL", publicURL)
	const email = "nueva@example.test"

	add := tests.ApiScenario{
		Name: "owner adds a new person", Method: http.MethodPost, URL: membersURL(coretest.HouseA),
		Body:    coretest.Body(t, map[string]any{"email": email, "name": "Nueva"}),
		Headers: w.Auth(coretest.Alice), ExpectedStatus: 200, ExpectedContent: []string{`"role":"member"`}, Delay: mailDelay,
		TestAppFactory: factory, DisableTestAppCleanup: true,
	}
	add.Test(t)

	app := factory(t)
	u, err := app.FindAuthRecordByEmail("users", email)
	if err != nil {
		t.Fatal(err)
	}
	session := redeem(t, factory, "emergency link", newLink(t, app, u.Id), 200, `"token":"`)

	var otpID, code string
	request := tests.ApiScenario{
		Name: "request otp on another device", Method: http.MethodPost, URL: requestOTPURL,
		Body:           coretest.Body(t, map[string]any{"email": email}),
		ExpectedStatus: 200, ExpectedContent: []string{`"otpId":`},
		Delay: mailDelay, TestAppFactory: factory, DisableTestAppCleanup: true,
		AfterTestFunc: func(t testing.TB, app *tests.TestApp, res *http.Response) {
			var out struct{ OtpID string }
			if err := json.Unmarshal([]byte(readBody(t, res)), &out); err != nil {
				t.Fatal(err)
			}
			otpID = out.OtpID
			msg := app.TestMailer.LastMessage()
			if !strings.EqualFold(msg.To[0].Address, email) {
				t.Fatalf("last mail to %s, want %s", msg.To[0].Address, email)
			}
			code = regexp.MustCompile(`\b\d{6}\b`).FindString(msg.HTML)
		},
	}
	request.Test(t)

	login := tests.ApiScenario{
		Name: "first login by code", Method: http.MethodPost, URL: authOTPURL,
		Body:           coretest.Body(t, map[string]any{"otpId": otpID, "password": code}),
		ExpectedStatus: 200, ExpectedContent: []string{`"token":"`, `"verified":true`},
		TestAppFactory: factory, DisableTestAppCleanup: true,
	}
	login.Test(t)

	refresh := tests.ApiScenario{
		Name: "the link session is still valid", Method: http.MethodPost, URL: "/api/collections/users/auth-refresh",
		Headers: map[string]string{"Authorization": session}, ExpectedStatus: 200, ExpectedContent: []string{`"token":"`},
		TestAppFactory: factory, DisableTestAppCleanup: true,
	}
	refresh.Test(t)
}
