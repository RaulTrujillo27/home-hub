package core_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tests"
	"github.com/pocketbase/pocketbase/tools/logger"

	hubcore "github.com/raultrujillo27/home-hub/server/internal/core"
	"github.com/raultrujillo27/home-hub/server/internal/core/coretest"
)

const (
	accessURL   = "/api/hub/access"
	invalidLink = "Enlace no válido o caducado"
	noUser      = "nouser000000000"
)

func accessLinksURL(user string) string { return "/api/hub/admin/access-links/" + user }

func tokenOf(t testing.TB, link string) string {
	t.Helper()
	prefix := publicURL + "/access#"
	if !strings.HasPrefix(link, prefix) {
		t.Fatalf("link %q does not start with %q", link, prefix)
	}
	token := strings.TrimPrefix(link, prefix)
	if len(token) != 43 { // 32 bytes, base64url without padding
		t.Fatalf("token length = %d, want 43", len(token))
	}
	return token
}

func sha256Hex(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

func redeem(t *testing.T, factory func(testing.TB) *tests.TestApp, name, token string, status int, content ...string) string {
	t.Helper()
	var session string
	s := tests.ApiScenario{
		Name: name, Method: http.MethodPost, URL: accessURL,
		Body:           coretest.Body(t, map[string]any{"token": token}),
		ExpectedStatus: status, ExpectedContent: content,
		TestAppFactory: factory, DisableTestAppCleanup: true,
		AfterTestFunc: func(t testing.TB, _ *tests.TestApp, res *http.Response) {
			if status != 200 {
				return
			}
			var out struct{ Token string }
			if err := json.Unmarshal([]byte(readBody(t, res)), &out); err != nil {
				t.Fatal(err)
			}
			session = out.Token
		},
	}
	s.Test(t)
	return session
}

func newLink(t testing.TB, app core.App, user string) string {
	t.Helper()
	link, expires, err := hubcore.CreateAccessLink(app, user, coretest.Admin)
	if err != nil {
		t.Fatal(err)
	}
	if ttl := time.Until(expires); ttl < 23*time.Hour+59*time.Minute || ttl > 24*time.Hour {
		t.Fatalf("expires in %v, want 24 h", ttl)
	}
	return tokenOf(t, link)
}

func TestCreateAccessLinkPermissions(t *testing.T) {
	t.Setenv("HUB_PUBLIC_URL", publicURL+"/")
	var suToken string
	w := coretest.NewWorld(t, func(app core.App) error {
		su, err := hubcoreSuperuser(app)
		if err != nil {
			return err
		}
		suToken, err = su.NewAuthToken()
		return err
	})
	run(t, w, []tests.ApiScenario{
		{Name: "anonymous", Method: http.MethodPost, URL: accessLinksURL(coretest.Alice), ExpectedStatus: 401, ExpectedContent: []string{`"data":{}`}, AfterTestFunc: countIs("access_links", 0)},
		{Name: "superuser token", Method: http.MethodPost, URL: accessLinksURL(coretest.Alice), Headers: map[string]string{"Authorization": suToken}, ExpectedStatus: 401, ExpectedContent: []string{`"data":{}`}, AfterTestFunc: countIs("access_links", 0)},
		{Name: "owner (not admin)", Method: http.MethodPost, URL: accessLinksURL(coretest.Carol), Headers: w.Auth(coretest.Alice), ExpectedStatus: 403, ExpectedContent: []string{"Solo el admin de plataforma"}, AfterTestFunc: countIs("access_links", 0)},
		{Name: "not admin, unknown user: same 403", Method: http.MethodPost, URL: accessLinksURL(noUser), Headers: w.Auth(coretest.Alice), ExpectedStatus: 403, ExpectedContent: []string{"Solo el admin de plataforma"}, AfterTestFunc: countIs("access_links", 0)},
		{Name: "admin, unknown user", Method: http.MethodPost, URL: accessLinksURL(noUser), Headers: w.Auth(coretest.Admin), ExpectedStatus: 404, ExpectedContent: []string{"No existe ese usuario"}, AfterTestFunc: countIs("access_links", 0)},
		{
			Name: "admin", Method: http.MethodPost, URL: accessLinksURL(coretest.Alice), Headers: w.Auth(coretest.Admin),
			ExpectedStatus: 200, ExpectedContent: []string{`"link":"` + publicURL + `/access#`, `"expiresAt":"`},
			BeforeTestFunc: func(_ testing.TB, app *tests.TestApp, _ *core.ServeEvent) { enableLogs(app) },
			AfterTestFunc: func(t testing.TB, app *tests.TestApp, res *http.Response) {
				if cc := res.Header.Get("Cache-Control"); cc != "no-store" {
					t.Errorf("Cache-Control = %q, want no-store", cc)
				}
				body := readBody(t, res)
				var out struct{ Link string }
				if err := json.Unmarshal([]byte(body), &out); err != nil {
					t.Fatal(err)
				}
				token := tokenOf(t, out.Link)
				links, err := app.FindAllRecords("access_links")
				if err != nil || len(links) != 1 {
					t.Fatalf("access_links = %d (%v), want 1", len(links), err)
				}
				l := links[0]
				if l.GetString("user") != coretest.Alice || l.GetString("created_by") != coretest.Admin || !l.GetDateTime("used_at").IsZero() {
					t.Errorf("link = %v", l.FieldsData())
				}
				var resp struct{ ExpiresAt string }
				if err := json.Unmarshal([]byte(body), &resp); err != nil || resp.ExpiresAt != l.GetDateTime("expires_at").Time().Format(time.RFC3339Nano) {
					t.Errorf("expiresAt = %q, want the stored %v (%v)", resp.ExpiresAt, l.GetDateTime("expires_at"), err)
				}
				if got := l.GetString("token_hash"); got != sha256Hex(token) {
					t.Errorf("token_hash = %q, want sha256 of the token", got)
				}
				ttl := time.Until(l.GetDateTime("expires_at").Time())
				if ttl < 23*time.Hour+59*time.Minute || ttl > 24*time.Hour {
					t.Errorf("expires in %v, want 24 h", ttl)
				}
				// The plain token is nowhere in the database nor in the logs.
				var n int
				if err := app.DB().NewQuery("SELECT COUNT(*) FROM access_links WHERE user||token_hash||created_by||expires_at||used_at LIKE {:t}").Bind(dbx.Params{"t": "%" + token + "%"}).Row(&n); err != nil || n != 0 {
					t.Errorf("plain token stored in access_links (%d, %v)", n, err)
				}
				assertNotLogged(t, app, token)
			},
		},
	})
}

// enableLogs turns on log retention, which tests.NewTestApp disables.
func enableLogs(app *tests.TestApp) { app.Settings().Logs.MaxDays = 1 }

// assertNotLogged flushes the app logs and checks none contains the secret.
func assertNotLogged(t testing.TB, app *tests.TestApp, secret string) {
	t.Helper()
	h, ok := app.Logger().Handler().(*logger.BatchHandler)
	if !ok {
		t.Fatalf("unexpected log handler %T", app.Logger().Handler())
	}
	// Request logs are queued asynchronously: wait for them, then write them
	// synchronously.
	var total, leaked int
	for deadline := time.Now().Add(3 * time.Second); total == 0 && time.Now().Before(deadline); {
		time.Sleep(20 * time.Millisecond)
		if err := h.WriteAll(context.WithValue(context.Background(), logger.BlockKey, true)); err != nil {
			t.Fatal(err)
		}
		if err := app.AuxDB().NewQuery("SELECT COUNT(*) FROM _logs").Row(&total); err != nil {
			t.Fatal(err)
		}
	}
	if err := app.AuxDB().NewQuery("SELECT COUNT(*) FROM _logs WHERE message||data LIKE {:s}").Bind(dbx.Params{"s": "%" + secret + "%"}).Row(&leaked); err != nil {
		t.Fatal(err)
	}
	if total == 0 {
		t.Fatal("no logs were written: the check would prove nothing")
	}
	if leaked != 0 {
		t.Errorf("%d log entries contain the token", leaked)
	}
}

func TestRedeemAccessLink(t *testing.T) {
	w := coretest.NewWorld(t, nil)
	factory := sharedApp(t, w)
	app := factory(t)
	enableLogs(app)
	t.Setenv("HUB_PUBLIC_URL", publicURL)
	token := newLink(t, app, coretest.Alice)

	session := redeem(t, factory, "valid link", token, 200, `"token":"`, `"id":"`+coretest.Alice+`"`)
	refresh := tests.ApiScenario{
		Name: "the session belongs to alice", Method: http.MethodPost, URL: "/api/collections/users/auth-refresh",
		Headers: map[string]string{"Authorization": session}, ExpectedStatus: 200,
		ExpectedContent: []string{`"token":"`, `"id":"` + coretest.Alice + `"`},
		TestAppFactory:  factory, DisableTestAppCleanup: true,
	}
	refresh.Test(t)

	l, err := app.FindFirstRecordByData("access_links", "token_hash", sha256Hex(token))
	if err != nil {
		t.Fatal(err)
	}
	if l.GetDateTime("used_at").IsZero() {
		t.Error("used_at not set after redeeming")
	}
	assertNotLogged(t, app, token)

	redeem(t, factory, "used link", token, 400, invalidLink)
	redeem(t, factory, "unknown token", strings.Repeat("A", 43), 400, invalidLink)
	redeem(t, factory, "empty token", "", 400, invalidLink)

	expired := newLink(t, app, coretest.Bob)
	e, err := app.FindFirstRecordByData("access_links", "token_hash", sha256Hex(expired))
	if err != nil {
		t.Fatal(err)
	}
	e.Set("expires_at", time.Now().Add(-time.Second))
	if err := app.Save(e); err != nil {
		t.Fatal(err)
	}
	redeem(t, factory, "expired link", expired, 400, invalidLink)
	if n := app.TestMailer.TotalSend(); n != 0 {
		t.Errorf("emails = %d, want 0", n)
	}
}

func TestNewAccessLinkInvalidatesPrevious(t *testing.T) {
	w := coretest.NewWorld(t, nil)
	factory := sharedApp(t, w)
	app := factory(t)
	t.Setenv("HUB_PUBLIC_URL", publicURL)

	other := newLink(t, app, coretest.Bob)
	used := newLink(t, app, coretest.Alice)
	redeem(t, factory, "redeem first alice link", used, 200, `"id":"`+coretest.Alice+`"`)
	first := newLink(t, app, coretest.Alice)
	second := newLink(t, app, coretest.Alice)

	redeem(t, factory, "previous unused link", first, 400, invalidLink)
	redeem(t, factory, "newest link", second, 200, `"id":"`+coretest.Alice+`"`)
	redeem(t, factory, "other user's link is untouched", other, 200, `"id":"`+coretest.Bob+`"`)
	// The used link stays as a record of the access.
	if _, err := app.FindFirstRecordByData("access_links", "token_hash", sha256Hex(used)); err != nil {
		t.Errorf("used link was deleted: %v", err)
	}
}

func TestRedeemAccessLinkConcurrent(t *testing.T) {
	w := coretest.NewWorld(t, nil)
	app := w.App(t)
	defer app.Cleanup()
	t.Setenv("HUB_PUBLIC_URL", publicURL)
	token := newLink(t, app, coretest.Alice)

	var wins, losses atomic.Int32
	var wg sync.WaitGroup
	for range 20 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			u, err := hubcore.RedeemAccessLink(app, token)
			switch {
			case err == nil && u.Id == coretest.Alice:
				wins.Add(1)
			case err != nil && strings.Contains(err.Error(), invalidLink):
				losses.Add(1)
			default:
				t.Errorf("unexpected result: %v, %v", u, err)
			}
		}()
	}
	wg.Wait()
	if wins.Load() != 1 || losses.Load() != 19 {
		t.Errorf("wins = %d, losses = %d; want exactly one winner", wins.Load(), losses.Load())
	}
}

func TestAccessRateLimited(t *testing.T) {
	w := coretest.NewWorld(t, nil)
	factory := sharedApp(t, w)
	for i := 1; i <= 30; i++ {
		redeem(t, factory, "attempt", strings.Repeat("B", 43), 400, invalidLink)
	}
	redeem(t, factory, "over the /api/hub/ limit", strings.Repeat("B", 43), 429, "Demasiadas peticiones")
}

func TestPrintAccessLink(t *testing.T) {
	w := coretest.NewWorld(t, nil)
	factory := sharedApp(t, w)
	app := factory(t)
	t.Setenv("HUB_PUBLIC_URL", publicURL)
	app.Settings().SMTP.Enabled = false // the command never needs email

	var out bytes.Buffer
	if err := hubcore.PrintAccessLink(app, &out, "  USERADMIN000000@Example.TEST "); err != nil {
		t.Fatal(err)
	}
	token := tokenOf(t, strings.TrimSuffix(out.String(), "\n"))
	l, err := app.FindFirstRecordByData("access_links", "token_hash", sha256Hex(token))
	if err != nil {
		t.Fatal(err)
	}
	if l.GetString("user") != coretest.Admin || l.GetString("created_by") != coretest.Admin {
		t.Errorf("link = %v", l.FieldsData())
	}
	redeem(t, factory, "printed link works", token, 200, `"id":"`+coretest.Admin+`"`)

	out.Reset()
	err = hubcore.PrintAccessLink(app, &out, "nobody@example.test")
	if err == nil || !strings.Contains(err.Error(), "No existe ninguna cuenta con ese email") {
		t.Errorf("err = %v, want the Spanish not-found error", err)
	}
	if strings.Contains(err.Error(), "nobody") {
		t.Errorf("error echoes the email: %v", err)
	}
	if out.Len() != 0 {
		t.Errorf("stdout = %q, want empty", out.String())
	}
	if n := app.TestMailer.TotalSend(); n != 0 {
		t.Errorf("emails = %d, want 0", n)
	}
}

func TestAccessLinkCommand(t *testing.T) {
	w := coretest.NewWorld(t, nil)
	app := w.App(t)
	defer app.Cleanup()
	t.Setenv("HUB_PUBLIC_URL", publicURL)

	cmd := hubcore.NewAccessLinkCommand(app)
	if !strings.HasPrefix(cmd.Use, "access-link") {
		t.Fatalf("use = %q", cmd.Use)
	}
	var out bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetArgs([]string{aliceEmail})
	if err := cmd.Execute(); err != nil {
		t.Fatal(err)
	}
	tokenOf(t, strings.TrimSpace(out.String()))

	out.Reset()
	cmd.SetArgs([]string{})
	if err := cmd.Execute(); err == nil || out.Len() != 0 {
		t.Errorf("missing email: err = %v, stdout = %q", err, out.String())
	}
}

// TestAccessLinkTokenNeverLogged follows the browser flow: the link carries
// the token in the fragment, which is never sent, so neither the request URL
// nor the Referer of the redeem request can leak it into _logs.
func TestAccessLinkTokenNeverLogged(t *testing.T) {
	w := coretest.NewWorld(t, nil)
	factory := sharedApp(t, w)
	app := factory(t)
	enableLogs(app)
	app.Settings().Logs.LogIP = true
	t.Setenv("HUB_PUBLIC_URL", publicURL)

	var link string
	create := tests.ApiScenario{
		Name: "admin creates the link", Method: http.MethodPost, URL: accessLinksURL(coretest.Alice),
		Headers: w.Auth(coretest.Admin), ExpectedStatus: 200, ExpectedContent: []string{`"link":"`},
		TestAppFactory: factory, DisableTestAppCleanup: true,
		AfterTestFunc: func(t testing.TB, _ *tests.TestApp, res *http.Response) {
			var out struct{ Link string }
			if err := json.Unmarshal([]byte(readBody(t, res)), &out); err != nil {
				t.Fatal(err)
			}
			link = out.Link
		},
	}
	create.Test(t)
	token := tokenOf(t, link)
	page, _, _ := strings.Cut(link, "#") // what the browser requests and sends as Referer

	s := tests.ApiScenario{
		Name: "redeem from the access page", Method: http.MethodPost, URL: accessURL,
		Body:    coretest.Body(t, map[string]any{"token": token}),
		Headers: map[string]string{"Referer": page, "User-Agent": "test-browser"}, ExpectedStatus: 200,
		ExpectedContent: []string{`"id":"` + coretest.Alice + `"`},
		TestAppFactory:  factory, DisableTestAppCleanup: true,
		AfterTestFunc: func(t testing.TB, _ *tests.TestApp, res *http.Response) {
			if rp := res.Header.Get("Referrer-Policy"); rp != "no-referrer" {
				t.Errorf("Referrer-Policy = %q, want no-referrer", rp)
			}
		},
	}
	s.Test(t)
	redeem(t, factory, "replay", token, 400, invalidLink)
	assertNotLogged(t, app, token)
}
