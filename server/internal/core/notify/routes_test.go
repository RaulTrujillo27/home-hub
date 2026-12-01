package notify_test

import (
	"context"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tests"

	"github.com/raultrujillo27/home-hub/server/internal/core/coretest"
	"github.com/raultrujillo27/home-hub/server/internal/core/notify"
)

const chromeAndroid = "Mozilla/5.0 (Linux; Android 14; Pixel 8) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Mobile Safari/537.36"

// routeWorld seeds Bob with a subscription (RecordB) and Alice with one (RecordA).
func routeWorld(t *testing.T) *coretest.World {
	t.Helper()
	w := coretest.NewWorld(t, func(app core.App) error {
		for _, h := range []string{coretest.HouseA, coretest.HouseB, coretest.HouseC} {
			coretest.Save(t, app, "household_modules", "hm"+h[:11]+"tm", map[string]any{"household": h, "module_id": "testmod", "enabled": true})
		}
		coretest.Save(t, app, "household_modules", "hmothermodb0000", map[string]any{"household": coretest.HouseB, "module_id": "othermod", "enabled": true})
		pa, aa := subKeys(t)
		coretest.Save(t, app, "push_subscriptions", coretest.RecordA, map[string]any{"user": alice, "endpoint": endpointOf(alice, 1), "p256dh": pa, "auth": aa})
		pb, ab := subKeys(t)
		coretest.Save(t, app, "push_subscriptions", coretest.RecordB, map[string]any{"user": bob, "endpoint": endpointOf(bob, 1), "p256dh": pb, "auth": ab})
		coretest.Save(t, app, "push_preferences", "", map[string]any{"user": bob, "type": typeEvent, "enabled": false})
		return nil
	})
	w.Register = registerTestTypes
	return w
}

func with(h map[string]string, kv ...string) map[string]string {
	out := map[string]string{}
	for k, v := range h {
		out[k] = v
	}
	for i := 0; i+1 < len(kv); i += 2 {
		out[kv[i]] = kv[i+1]
	}
	return out
}

func subBody(t testing.TB, endpoint string) *strings.Reader {
	p, a := subKeys(t)
	return coretest.Body(t, map[string]any{"endpoint": endpoint, "keys": map[string]any{"p256dh": p, "auth": a}})
}

func ownerOf(endpoint, user string) func(testing.TB, *tests.TestApp, *http.Response) {
	return func(t testing.TB, app *tests.TestApp, _ *http.Response) {
		r, err := app.FindFirstRecordByData("push_subscriptions", "endpoint", endpoint)
		if user == "" {
			if err == nil {
				t.Fatalf("subscription still exists (owner %s)", r.GetString("user"))
			}
			return
		}
		if err != nil {
			t.Fatalf("subscription missing: %v", err)
		}
		if r.GetString("user") != user {
			t.Fatalf("owner = %s, want %s", r.GetString("user"), user)
		}
	}
}

var pushOn = func(_ testing.TB, app *tests.TestApp, _ *core.ServeEvent) { enablePush(app) }

func TestConfigRoute(t *testing.T) {
	w := routeWorld(t)
	v := newVAPID(t)
	coretest.Run(t, w.App, []tests.ApiScenario{
		{Name: "guest", Method: http.MethodGet, URL: "/api/hub/push/config", ExpectedStatus: 401},
		{Name: "disabled", Method: http.MethodGet, URL: "/api/hub/push/config", Headers: w.Auth(alice), ExpectedStatus: 200,
			ExpectedContent: []string{`"enabled":false`, `"publicKey":""`}},
		{Name: "enabled", Method: http.MethodGet, URL: "/api/hub/push/config", Headers: w.Auth(alice), ExpectedStatus: 200,
			BeforeTestFunc:  func(_ testing.TB, app *tests.TestApp, _ *core.ServeEvent) { notify.Configure(app, v) },
			ExpectedContent: []string{`"enabled":true`, `"publicKey":"` + v.PublicKey + `"`}, NotExpectedContent: []string{notify.PrivateKeyOf(v)}},
	})
}

func TestSubscribeRoute(t *testing.T) {
	w := routeWorld(t)
	url := "/api/hub/push/subscriptions"
	newEndpoint := "https://web.push.apple.com/QGx-new"
	count := func(user string, want int) func(testing.TB, *tests.TestApp, *http.Response) {
		return func(t testing.TB, app *tests.TestApp, _ *http.Response) {
			n, err := app.CountRecords("push_subscriptions", dbx.HashExp{"user": user})
			if err != nil {
				t.Fatal(err)
			}
			if int(n) != want {
				t.Fatalf("subscriptions of %s = %d, want %d", user, n, want)
			}
		}
	}
	bad := func(name, endpoint string) tests.ApiScenario {
		return tests.ApiScenario{Name: name, Method: http.MethodPost, URL: url, Body: subBody(t, endpoint), Headers: w.Auth(alice),
			BeforeTestFunc: pushOn, ExpectedStatus: 400, AfterTestFunc: ownerOf(endpoint, "")}
	}
	coretest.Run(t, w.App, []tests.ApiScenario{
		{Name: "guest", Method: http.MethodPost, URL: url, Body: subBody(t, newEndpoint), ExpectedStatus: 401, BeforeTestFunc: pushOn},
		{Name: "push disabled", Method: http.MethodPost, URL: url, Body: subBody(t, newEndpoint), Headers: w.Auth(alice), ExpectedStatus: 400, AfterTestFunc: ownerOf(newEndpoint, "")},
		{Name: "new", Method: http.MethodPost, URL: url, Body: subBody(t, newEndpoint), Headers: with(w.Auth(alice), "User-Agent", chromeAndroid),
			BeforeTestFunc: pushOn, ExpectedStatus: 204,
			AfterTestFunc: func(t testing.TB, app *tests.TestApp, res *http.Response) {
				ownerOf(newEndpoint, alice)(t, app, res)
				r, _ := app.FindFirstRecordByData("push_subscriptions", "endpoint", newEndpoint)
				if r.GetString("device") != "Chrome · Android" {
					t.Fatalf("device = %q", r.GetString("device"))
				}
			}},
		{Name: "same endpoint again is an upsert", Method: http.MethodPost, URL: url, Body: subBody(t, endpointOf(alice, 1)), Headers: w.Auth(alice),
			BeforeTestFunc: pushOn, ExpectedStatus: 204, AfterTestFunc: count(alice, 1)},
		{Name: "endpoint of another person moves to the caller", Method: http.MethodPost, URL: url, Body: subBody(t, endpointOf(bob, 1)), Headers: w.Auth(alice),
			BeforeTestFunc: pushOn, ExpectedStatus: 204, AfterTestFunc: ownerOf(endpointOf(bob, 1), alice)},
		bad("plain http", "http://fcm.googleapis.com/fcm/send/x"),
		bad("host outside the list", "https://push.evil.example/x"),
		bad("look-alike host", "https://fcm.googleapis.com.evil.example/x"),
		bad("allowed suffix resolving to a private IP", "https://internal.push.apple.com/x"),
		bad("ip literal", "https://127.0.0.1/x"),
		bad("userinfo", "https://user@fcm.googleapis.com/fcm/send/x"),
		bad("other port", "https://fcm.googleapis.com:8443/fcm/send/x"),
		bad("too long", "https://fcm.googleapis.com/fcm/send/"+strings.Repeat("a", 1100)),
		{Name: "bad keys", Method: http.MethodPost, URL: url, Headers: w.Auth(alice), BeforeTestFunc: pushOn, ExpectedStatus: 400,
			Body: coretest.Body(t, map[string]any{"endpoint": newEndpoint, "keys": map[string]any{"p256dh": "AAAA", "auth": "AAAA"}}), AfterTestFunc: ownerOf(newEndpoint, "")},
		{Name: "at most 10 per person: the oldest goes", Method: http.MethodPost, URL: url, Body: subBody(t, newEndpoint), Headers: w.Auth(alice), ExpectedStatus: 204,
			BeforeTestFunc: func(t testing.TB, app *tests.TestApp, e *core.ServeEvent) {
				pushOn(t, app, e)
				for i := 2; i <= 10; i++ {
					saveSub(t, app, alice, endpointOf(alice, i))
				}
			},
			AfterTestFunc: func(t testing.TB, app *tests.TestApp, res *http.Response) {
				count(alice, 10)(t, app, res)
				ownerOf(endpointOf(alice, 1), "")(t, app, res)
				ownerOf(newEndpoint, alice)(t, app, res)
				count(bob, 1)(t, app, res)
			}},
	})
}

func TestUnsubscribeRoute(t *testing.T) {
	w := routeWorld(t)
	url := "/api/hub/push/subscriptions"
	del := func(endpoint string) *strings.Reader {
		return coretest.Body(t, map[string]any{"endpoint": endpoint})
	}
	coretest.Run(t, w.App, []tests.ApiScenario{
		{Name: "guest", Method: http.MethodDelete, URL: url, Body: del(endpointOf(alice, 1)), ExpectedStatus: 401, AfterTestFunc: ownerOf(endpointOf(alice, 1), alice)},
		{Name: "own", Method: http.MethodDelete, URL: url, Body: del(endpointOf(alice, 1)), Headers: w.Auth(alice), ExpectedStatus: 204, AfterTestFunc: ownerOf(endpointOf(alice, 1), "")},
		{Name: "another person's is kept", Method: http.MethodDelete, URL: url, Body: del(endpointOf(bob, 1)), Headers: w.Auth(alice), ExpectedStatus: 204, AfterTestFunc: ownerOf(endpointOf(bob, 1), bob)},
		{Name: "same household is not enough", Method: http.MethodDelete, URL: url, Body: del(endpointOf(alice, 1)), Headers: w.Auth(carol), ExpectedStatus: 204, AfterTestFunc: ownerOf(endpointOf(alice, 1), alice)},
		{Name: "unknown is idempotent", Method: http.MethodDelete, URL: url, Body: del("https://fcm.googleapis.com/fcm/send/none"), Headers: w.Auth(alice), ExpectedStatus: 204},
	})
}

func TestPreferencesRoutes(t *testing.T) {
	w := routeWorld(t)
	url := "/api/hub/push/preferences"
	prefOf := func(user, typ string, want bool) func(testing.TB, *tests.TestApp, *http.Response) {
		return func(t testing.TB, app *tests.TestApp, _ *http.Response) {
			r, err := app.FindFirstRecordByFilter("push_preferences", "user = {:u} && type = {:t}", dbx.Params{"u": user, "t": typ})
			if err != nil {
				t.Fatalf("preference %s/%s: %v", user, typ, err)
			}
			if r.GetBool("enabled") != want {
				t.Fatalf("preference %s/%s = %v", user, typ, r.GetBool("enabled"))
			}
		}
	}
	noPref := func(user, typ string) func(testing.TB, *tests.TestApp, *http.Response) {
		return func(t testing.TB, app *tests.TestApp, _ *http.Response) {
			if _, err := app.FindFirstRecordByFilter("push_preferences", "user = {:u} && type = {:t}", dbx.Params{"u": user, "t": typ}); err == nil {
				t.Fatalf("preference %s/%s was created", user, typ)
			}
		}
	}
	coretest.Run(t, w.App, []tests.ApiScenario{
		{Name: "guest", Method: http.MethodGet, URL: url, ExpectedStatus: 401},
		{Name: "catalog of the caller's modules with defaults", Method: http.MethodGet, URL: url, Headers: w.Auth(alice), ExpectedStatus: 200,
			ExpectedContent: []string{
				`{"type":"testmod.event","module":"testmod","label":"Eventos de prueba","enabled":true}`,
				`{"type":"testmod.quiet","module":"testmod","label":"Avisos discretos","enabled":false}`,
			},
			NotExpectedContent: []string{typeOther}},
		{Name: "another person's choices are not mixed", Method: http.MethodGet, URL: url, Headers: w.Auth(bob), ExpectedStatus: 200,
			ExpectedContent: []string{`{"type":"testmod.event","module":"testmod","label":"Eventos de prueba","enabled":false}`, `"type":"othermod.thing"`}},
		{Name: "set", Method: http.MethodPut, URL: url, Headers: w.Auth(alice), Body: coretest.Body(t, map[string]any{typeEvent: false, typeQuiet: true}), ExpectedStatus: 200,
			ExpectedContent: []string{`{"type":"testmod.event","module":"testmod","label":"Eventos de prueba","enabled":false}`, `"type":"testmod.quiet","module":"testmod","label":"Avisos discretos","enabled":true`},
			AfterTestFunc: func(t testing.TB, app *tests.TestApp, res *http.Response) {
				prefOf(alice, typeEvent, false)(t, app, res)
				prefOf(alice, typeQuiet, true)(t, app, res)
				prefOf(bob, typeEvent, false)(t, app, res)
			}},
		{Name: "update existing", Method: http.MethodPut, URL: url, Headers: w.Auth(bob), Body: coretest.Body(t, map[string]any{typeEvent: true}), ExpectedStatus: 200,
			AfterTestFunc: prefOf(bob, typeEvent, true), ExpectedContent: []string{`"type":"testmod.event","module":"testmod","label":"Eventos de prueba","enabled":true`}},
		{Name: "type of a module the caller does not have", Method: http.MethodPut, URL: url, Headers: w.Auth(alice), Body: coretest.Body(t, map[string]any{typeOther: false}), ExpectedStatus: 400, AfterTestFunc: noPref(alice, typeOther)},
		{Name: "unknown type", Method: http.MethodPut, URL: url, Headers: w.Auth(alice), Body: coretest.Body(t, map[string]any{"nope.nope": false, typeEvent: false}), ExpectedStatus: 400, AfterTestFunc: noPref(alice, typeEvent)},
		{Name: "not a boolean", Method: http.MethodPut, URL: url, Headers: w.Auth(alice), Body: strings.NewReader(`{"testmod.event":"no"}`), ExpectedStatus: 400, AfterTestFunc: noPref(alice, typeEvent)},
	})
}

func TestTestPushRoute(t *testing.T) {
	w := routeWorld(t)
	url := "/api/hub/push/test"
	var f *fakeSender
	on := func(_ testing.TB, app *tests.TestApp, _ *core.ServeEvent) { f, _ = enablePush(app) }
	onlyAlice := func(t testing.TB, _ *tests.TestApp, _ *http.Response) {
		if len(f.all()) != 1 || f.all()[0].Endpoint != endpointOf(alice, 1) {
			t.Fatalf("sends = %+v, want only alice's device", f.all())
		}
	}
	coretest.Run(t, w.App, []tests.ApiScenario{
		{Name: "guest", Method: http.MethodPost, URL: url, ExpectedStatus: 401, BeforeTestFunc: on},
		{Name: "push disabled", Method: http.MethodPost, URL: url, Headers: w.Auth(alice), ExpectedStatus: 400},
		{Name: "own devices only", Method: http.MethodPost, URL: url, Headers: w.Auth(alice), BeforeTestFunc: on, ExpectedStatus: 200,
			ExpectedContent: []string{`"sent":1`}, AfterTestFunc: onlyAlice},
		{Name: "no devices", Method: http.MethodPost, URL: url, Headers: w.Auth(carol), BeforeTestFunc: on, ExpectedStatus: 400},
		{Name: "once per minute", Method: http.MethodPost, URL: url, Headers: w.Auth(alice), ExpectedStatus: 429,
			BeforeTestFunc: func(t testing.TB, app *tests.TestApp, e *core.ServeEvent) {
				on(t, app, e)
				if _, err := notify.SendTest(app, alice); err != nil {
					t.Fatal(err)
				}
			},
			AfterTestFunc: onlyAlice},
	})
}

func TestTestPushAllowedAgainAfterAMinute(t *testing.T) {
	app, f, c := pushApp(t, routeWorld(t))
	for i := 0; i < 2; i++ {
		if _, err := notify.SendTest(app, alice); err != nil {
			t.Fatalf("send %d: %v", i, err)
		}
		c.Add(61 * time.Second)
	}
	if len(f.all()) != 2 {
		t.Fatalf("sends = %d", len(f.all()))
	}
}

// Only one of several concurrent test requests passes the once-per-minute
// check.
func TestTestPushConcurrentOncePerMinute(t *testing.T) {
	app, f, _ := pushApp(t, routeWorld(t))
	var wg sync.WaitGroup
	var mu sync.Mutex
	ok, limited := 0, 0
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := notify.SendTest(app, alice)
			mu.Lock()
			defer mu.Unlock()
			if err == nil {
				ok++
			} else {
				limited++
			}
		}()
	}
	wg.Wait()
	if ok != 1 || limited != 9 || len(f.all()) != 1 {
		t.Fatalf("ok=%d limited=%d sends=%d", ok, limited, len(f.all()))
	}
}

// Without devices the attempt does not consume the minute.
func TestTestPushNoDevicesDoesNotConsumeTheMinute(t *testing.T) {
	app, f, _ := pushApp(t, routeWorld(t))
	if _, err := notify.SendTest(app, carol); err == nil {
		t.Fatal("expected no devices")
	}
	saveSub(t, app, carol, endpointOf(carol, 1))
	if _, err := notify.SendTest(app, carol); err != nil {
		t.Fatalf("second try: %v", err)
	}
	if len(f.all()) != 1 {
		t.Fatalf("sends = %d", len(f.all()))
	}
}

// Devices are sent to in parallel: 6 slow devices take well under 6× the delay.
func TestTestPushSendsInParallel(t *testing.T) {
	app, _, _ := pushApp(t, routeWorld(t))
	slow := &slowSender{delay: 300 * time.Millisecond}
	notify.SetSender(app, slow)
	for i := 2; i <= 6; i++ {
		saveSub(t, app, alice, endpointOf(alice, i))
	}
	start := time.Now()
	n, err := notify.SendTest(app, alice)
	if err != nil || n != 6 {
		t.Fatalf("sent %d, %v", n, err)
	}
	if d := time.Since(start); d > 1500*time.Millisecond {
		t.Fatalf("took %v: devices sent one after another", d)
	}
}

type slowSender struct{ delay time.Duration }

func (s *slowSender) Send(ctx context.Context, _ notify.Subscription, _ []byte, _ notify.SendOptions) error {
	select {
	case <-time.After(s.delay):
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
