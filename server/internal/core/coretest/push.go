package coretest

import (
	"context"
	"crypto/ecdh"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"sync"
	"testing"
	"time"

	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"

	"github.com/raultrujillo27/home-hub/server/internal/core/notify"
)

// Clock is a settable fake clock for push tests.
type Clock struct {
	mu sync.Mutex
	t  time.Time
}

// Now returns the current fake time.
func (c *Clock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

// Set moves the clock to t.
func (c *Clock) Set(t time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = t
}

// Add moves the clock by d.
func (c *Clock) Add(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = c.t.Add(d)
}

// Sent is one payload handed to the fake push transport.
type Sent struct {
	Endpoint string
	Payload  string
}

// PushRecorder is a notify.Sender that accepts every send and records it.
type PushRecorder struct {
	mu   sync.Mutex
	sent []Sent
}

// Send implements notify.Sender.
func (p *PushRecorder) Send(_ context.Context, sub notify.Subscription, payload []byte, _ notify.SendOptions) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.sent = append(p.sent, Sent{Endpoint: sub.Endpoint, Payload: string(payload)})
	return nil
}

// All returns what was sent so far.
func (p *PushRecorder) All() []Sent {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]Sent(nil), p.sent...)
}

// EnablePush turns push on in app with a recording sender and a fake clock
// starting at start (modules and notify read it through notify.Now).
func EnablePush(app core.App, start time.Time) (*PushRecorder, *Clock) {
	rec := &PushRecorder{}
	clock := &Clock{t: start}
	notify.SetSender(app, rec)
	notify.SetClock(app, clock.Now)
	return rec, clock
}

// Subscribe saves a push subscription for user (valid keys, fake endpoint).
func Subscribe(t testing.TB, app core.App, user string) {
	t.Helper()
	k, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	auth := make([]byte, 16)
	if _, err := rand.Read(auth); err != nil {
		t.Fatal(err)
	}
	Save(t, app, "push_subscriptions", "", map[string]any{
		"user": user, "endpoint": "https://fcm.googleapis.com/fcm/send/" + user,
		"p256dh": base64.RawURLEncoding.EncodeToString(k.PublicKey().Bytes()),
		"auth":   base64.RawURLEncoding.EncodeToString(auth), "device": "Chrome · Android",
	})
}

// Push is a queued delivery (push_deliveries) as module tests see it.
type Push struct {
	User, Household, Type, Key, Group, Status string
	Title, Body, URL, Tag                     string
	Topic, Urgency                            string
	Count                                     int
	NotBefore, ExpiresAt                      time.Time
}

// Pushes lists the deliveries of a notice type, oldest first.
func Pushes(t testing.TB, app core.App, typ string) []Push {
	t.Helper()
	rows, err := app.FindRecordsByFilter("push_deliveries", "type = {:t}", "created,user", 0, 0, dbx.Params{"t": typ})
	if err != nil {
		t.Fatal(err)
	}
	out := make([]Push, 0, len(rows))
	for _, r := range rows {
		var p struct{ Title, Body, URL, Tag string }
		if err := json.Unmarshal([]byte(r.GetString("payload")), &p); err != nil {
			t.Fatalf("payload of %s: %v", r.Id, err)
		}
		out = append(out, Push{
			User: r.GetString("user"), Household: r.GetString("household"), Type: r.GetString("type"),
			Key: r.GetString("key"), Group: r.GetString("group"), Status: r.GetString("status"),
			Title: p.Title, Body: p.Body, URL: p.URL, Tag: p.Tag,
			Topic: r.GetString("topic"), Urgency: r.GetString("urgency"), Count: r.GetInt("count"),
			NotBefore: r.GetDateTime("not_before").Time(), ExpiresAt: r.GetDateTime("expires_at").Time(),
		})
	}
	return out
}

// PushUsers returns the recipients of pushes, in order.
func PushUsers(pushes []Push) []string {
	out := make([]string, len(pushes))
	for i, p := range pushes {
		out[i] = p.User
	}
	return out
}

// AddUser creates a hub user (no token: for recipients that never call the
// API).
func AddUser(t testing.TB, app core.App, id, name string) {
	t.Helper()
	u := newRecord(t, app, "users", id, map[string]any{"name": name, "platform_role": "user"})
	u.SetEmail(id + "@example.test")
	u.SetRandomPassword()
	if err := app.Save(u); err != nil {
		t.Fatal(err)
	}
}
