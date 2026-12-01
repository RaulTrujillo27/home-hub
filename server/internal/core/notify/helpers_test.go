package notify_test

import (
	"context"
	"crypto/ecdh"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"net/netip"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tests"

	"github.com/raultrujillo27/home-hub/server/internal/core/coretest"
	"github.com/raultrujillo27/home-hub/server/internal/core/notify"
	"github.com/raultrujillo27/home-hub/server/internal/platform/safehttp"
)

// Test types: testmod is enabled in A, B and C; othermod only in B.
const (
	typeEvent = "testmod.event" // default on
	typeQuiet = "testmod.quiet" // default off
	typeItems = "testmod.items" // grouped, default on
	typeOther = "othermod.thing"
)

func registerTestTypes(app core.App) error {
	for _, ty := range []notify.Type{
		{ID: typeEvent, Module: "testmod", Label: "Eventos de prueba", Default: true},
		{ID: typeQuiet, Module: "testmod", Label: "Avisos discretos", Default: false},
		{ID: typeItems, Module: "testmod", Label: "Cosas añadidas", Default: true, Format: formatItems},
		{ID: typeOther, Module: "othermod", Label: "Otra cosa", Default: true},
	} {
		if err := notify.RegisterType(app, ty); err != nil {
			return err
		}
	}
	return nil
}

func formatItems(_ core.App, g notify.GroupState) (string, string, error) {
	return "Compra", fmt.Sprintf("%s han añadido %d cosas", strings.Join(g.Actors, " y "), g.Count), nil
}

func newWorld(t *testing.T) *coretest.World {
	t.Helper()
	w := coretest.NewWorld(t, func(app core.App) error {
		for _, h := range []string{coretest.HouseA, coretest.HouseB, coretest.HouseC} {
			coretest.Save(t, app, "household_modules", "hm"+h[:11]+"tm", map[string]any{"household": h, "module_id": "testmod", "enabled": true})
		}
		coretest.Save(t, app, "household_modules", "hmothermodb0000", map[string]any{"household": coretest.HouseB, "module_id": "othermod", "enabled": true})
		return nil
	})
	w.Register = registerTestTypes
	return w
}

// clock is a settable fake clock.
type clock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *clock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *clock) Add(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = c.t.Add(d)
}

// t0 is the real time (records also get real autodate timestamps).
var t0 = time.Now().UTC().Truncate(time.Second)

type sent struct {
	Endpoint string
	Payload  string
	Opts     notify.SendOptions
}

// fakeSender records every send and answers with status(endpoint) (201 by default).
type fakeSender struct {
	mu     sync.Mutex
	sent   []sent
	status func(endpoint string) int
}

func (f *fakeSender) Send(_ context.Context, sub notify.Subscription, payload []byte, opts notify.SendOptions) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.sent = append(f.sent, sent{Endpoint: sub.Endpoint, Payload: string(payload), Opts: opts})
	code := 201
	if f.status != nil {
		code = f.status(sub.Endpoint)
	}
	if code >= 200 && code < 300 {
		return nil
	}
	return &notify.StatusError{Code: code}
}

func (f *fakeSender) all() []sent {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]sent(nil), f.sent...)
}

// pushApp returns a scenario app with push enabled through a fake sender,
// a fake clock at t0 and endpoint checks that never touch the network.
func pushApp(t *testing.T, w *coretest.World) (*tests.TestApp, *fakeSender, *clock) {
	t.Helper()
	app := w.App(t)
	t.Cleanup(app.Cleanup)
	f, c := enablePush(app)
	return app, f, c
}

func enablePush(app core.App) (*fakeSender, *clock) {
	f := &fakeSender{}
	c := &clock{t: t0}
	notify.SetSender(app, f)
	notify.SetClock(app, c.Now)
	notify.SetHostCheck(app, fakeHostCheck)
	return f, c
}

// fakeHostCheck: hosts starting with "internal." resolve to a private IP.
func fakeHostCheck(_ context.Context, host string) error {
	if strings.HasPrefix(host, "internal.") {
		return safehttp.ErrBlockedDestination
	}
	if _, err := netip.ParseAddr(host); err == nil {
		return safehttp.CheckHost(context.Background(), host)
	}
	return nil
}

func endpointOf(user string, n int) string {
	return fmt.Sprintf("https://fcm.googleapis.com/fcm/send/%s-%d", user, n)
}

// subKeys returns a valid p256dh and auth pair.
func subKeys(t testing.TB) (string, string) {
	t.Helper()
	k, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	auth := make([]byte, 16)
	if _, err := rand.Read(auth); err != nil {
		t.Fatal(err)
	}
	return base64.RawURLEncoding.EncodeToString(k.PublicKey().Bytes()), base64.RawURLEncoding.EncodeToString(auth)
}

func saveSub(t testing.TB, app core.App, user, endpoint string) *core.Record {
	t.Helper()
	c, err := app.FindCollectionByNameOrId("push_subscriptions")
	if err != nil {
		t.Fatal(err)
	}
	p, a := subKeys(t)
	r := core.NewRecord(c)
	r.Load(map[string]any{"user": user, "endpoint": endpoint, "p256dh": p, "auth": a, "device": "Chrome · Android"})
	if err := app.Save(r); err != nil {
		t.Fatal(err)
	}
	return r
}

func deliveries(t testing.TB, app core.App, user string) []*core.Record {
	t.Helper()
	rs, err := app.FindAllRecords("push_deliveries", dbx.HashExp{"user": user})
	if err != nil {
		t.Fatal(err)
	}
	return rs
}

func onlyDelivery(t testing.TB, app core.App, user string) *core.Record {
	t.Helper()
	rs := deliveries(t, app, user)
	if len(rs) != 1 {
		t.Fatalf("deliveries of %s = %d, want 1", user, len(rs))
	}
	return rs[0]
}

func mustPublish(t testing.TB, app core.App, n notify.Notice) {
	t.Helper()
	if err := notify.Publish(app, n); err != nil {
		t.Fatalf("publish: %v", err)
	}
}

func mustDispatch(t testing.TB, app core.App) {
	t.Helper()
	if err := notify.Dispatch(app); err != nil {
		t.Fatalf("dispatch: %v", err)
	}
}

func setModule(t testing.TB, app core.App, house, module string, enabled bool) {
	t.Helper()
	r, err := app.FindFirstRecordByFilter("household_modules", "household = {:h} && module_id = {:m}", dbx.Params{"h": house, "m": module})
	if err != nil {
		t.Fatal(err)
	}
	r.Set("enabled", enabled)
	if err := app.Save(r); err != nil {
		t.Fatal(err)
	}
}

func setPref(t testing.TB, app core.App, user, typ string, enabled bool) {
	t.Helper()
	coretest.Save(t, app, "push_preferences", "", map[string]any{"user": user, "type": typ, "enabled": enabled})
}

func isBlocked(err error) bool { return errors.Is(err, safehttp.ErrBlockedDestination) }
