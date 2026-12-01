// Package notify is the core push notification service (E8, ARCHITECTURE §8).
//
// Modules register their notice types (RegisterType, from their Register)
// and publish notices (Publish); they never import webpush-go nor another
// module. The core keeps a durable outbox (push_deliveries) that a worker
// empties (Dispatch) through a Sender: Web Push today, FCM in E9.
//
// Isolation: every Notice belongs to ONE household. Publish drops recipients
// who are not members of it and Dispatch checks membership, the module, the
// preference and the expiry again right before sending.
//
// Delivery is at most once (D5): a row is claimed (pending → sending) before
// sending; a row left in sending by a crash becomes failed, never resent.
package notify

import (
	"context"
	"fmt"
	"log/slog"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/pocketbase/pocketbase/core"
)

// Delivery statuses.
const (
	StatusPending = "pending"
	StatusSending = "sending"
	StatusSent    = "sent"
	StatusFailed  = "failed"
	StatusSkipped = "skipped"
)

// Urgency is the Web Push Urgency header (RFC 8030 §5.3).
type Urgency string

// Urgencies.
const (
	UrgencyVeryLow Urgency = "very-low"
	UrgencyLow     Urgency = "low"
	UrgencyNormal  Urgency = "normal"
	UrgencyHigh    Urgency = "high"
)

// GroupState is what a grouped notice accumulated for one recipient: the sum
// of the counts and the actors (user ids, in order of first appearance).
type GroupState struct {
	Household string
	Count     int
	Actors    []string
}

// Type is a kind of notice a module can publish. Each person can turn it off
// (push_preferences); without a choice Default applies.
type Type struct {
	// ID is "<module>.<name>", e.g. "calendar.reminder".
	ID     string
	Module string
	// Label is the Spanish text of the switch in "Avisos".
	Label   string
	Default bool
	// Format builds title and body of a grouped notice (Notice.Group) from
	// what was accumulated for one recipient. It runs inside Publish's
	// transaction (use app for lookups) and must only use data of
	// g.Household. Required to publish grouped notices of this type.
	Format func(app core.App, g GroupState) (title, body string, err error)
}

// Notice is what a module publishes.
type Notice struct {
	Household  string
	Type       string
	Recipients []string // user ids; non-members of Household are dropped
	Actor      string   // never receives the notice ("" for none)
	// Key makes Publish idempotent: one delivery per recipient, type and key.
	// Required unless Group is set.
	Key string
	// Text shown on the lock screen: no places, notes, products, emails,
	// amounts nor data of another household (analysis §6).
	Title, Body string
	URL         string // app-relative path ("/h/<id>/calendar"), never absolute
	Tag         string // replaces the previous notification with the same tag
	Topic       string // Web Push Topic (collapses on the push service), ≤ 32 [A-Za-z0-9_-]
	NotBefore   time.Time
	ExpiresAt   time.Time // default 24 h; expired deliveries are skipped
	Urgency     Urgency
	// Group accumulates notices per recipient: Count is added to the
	// pending one and the text comes from the type's Format; it is sent
	// after a calm of 2 min and at most once every 30 min per group.
	Group string
	Count int
}

// Limits and timings.
const (
	maxTitle        = 80
	maxBody         = 300
	maxURL          = 512
	maxPayload      = 3072
	maxAttempts     = 3
	maxSubsPerUser  = 10
	defaultTTL      = 24 * time.Hour
	groupCalm       = 2 * time.Minute
	groupCap        = 30 * time.Minute
	staleSending    = 5 * time.Minute
	retention       = 30 * 24 * time.Hour
	sendTimeout     = 10 * time.Second
	sendConcurrency = 4
	dispatchBatch   = 200
)

var (
	typeIDRe = regexp.MustCompile(typeIDPattern)
	topicRe  = regexp.MustCompile(`^[A-Za-z0-9_-]{1,32}$`)
)

// runtime is the per-app state of the service, kept in app.Store().
type runtime struct {
	mu        sync.RWMutex
	types     []Type
	sender    Sender
	vapid     *VAPID
	now       func() time.Time
	allowHost func(host string) bool
	checkHost func(ctx context.Context, host string) error
	lastTest  map[string]time.Time
	lastPrune time.Time

	dispatching sync.Mutex
	wake        chan struct{}
}

const storeKey = "hub.notify"

func rt(app core.App) *runtime {
	return app.Store().GetOrSet(storeKey, func() any {
		return &runtime{
			now:       time.Now,
			allowHost: PushHostAllowed,
			checkHost: defaultCheckHost,
			lastTest:  map[string]time.Time{},
			wake:      make(chan struct{}, 1),
		}
	}).(*runtime)
}

func (r *runtime) clock() time.Time {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.now().UTC()
}

func (r *runtime) currentSender() Sender {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.sender
}

func (r *runtime) typ(id string) (Type, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	for _, t := range r.types {
		if t.ID == id {
			return t, true
		}
	}
	return Type{}, false
}

func (r *runtime) allTypes() []Type {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return slices.Clone(r.types)
}

func (r *runtime) signal() {
	select {
	case r.wake <- struct{}{}:
	default:
	}
}

// RegisterType adds a notice type of a module. Call it from the module's
// Register.
func RegisterType(app core.App, t Type) error {
	if !typeIDRe.MatchString(t.ID) || len(t.ID) > maxTypeID {
		return fmt.Errorf("notify: invalid type id %q", t.ID)
	}
	if t.Module == "" || !strings.HasPrefix(t.ID, t.Module+".") {
		return fmt.Errorf("notify: type %q must start with its module id %q", t.ID, t.Module)
	}
	if t.Label == "" {
		return fmt.Errorf("notify: type %q needs a label", t.ID)
	}
	r := rt(app)
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, other := range r.types {
		if other.ID == t.ID {
			return fmt.Errorf("notify: duplicate type %q", t.ID)
		}
	}
	r.types = append(r.types, t)
	return nil
}

// SetSender replaces the transport (tests, and FCM in E9). A non-nil sender
// enables push; nil disables it.
func SetSender(app core.App, s Sender) {
	r := rt(app)
	r.mu.Lock()
	defer r.mu.Unlock()
	r.sender = s
}

// SetClock replaces the clock used by Publish, Dispatch and the routes (tests).
func SetClock(app core.App, now func() time.Time) {
	r := rt(app)
	r.mu.Lock()
	defer r.mu.Unlock()
	r.now = now
}

// Now is the service clock (time.Now in production, SetClock in tests), in
// UTC. Module schedulers and hooks use it so that their decisions and
// Publish's agree.
func Now(app core.App) time.Time {
	return rt(app).clock()
}

// Configure sets the VAPID keys and the Web Push sender over safehttp; nil
// disables push.
func Configure(app core.App, v *VAPID) {
	r := rt(app)
	r.mu.Lock()
	defer r.mu.Unlock()
	r.vapid = v
	r.sender = nil
	if v != nil {
		r.sender = newSafeWebPushSender(v, r.allowHost)
	}
}

// Enabled reports whether this server can send push notifications.
func Enabled(app core.App) bool {
	return rt(app).currentSender() != nil
}

func publicKey(app core.App) string {
	r := rt(app)
	r.mu.RLock()
	defer r.mu.RUnlock()
	if r.vapid == nil {
		return ""
	}
	return r.vapid.PublicKey
}

// Register binds the routes, the worker and the core cron job (every
// minute: empty the outbox, fail stale sending rows, prune). Called by the
// core's Register.
func Register(app core.App) {
	bindRoutes(app)
	app.OnServe().BindFunc(func(se *core.ServeEvent) error {
		if err := se.App.Cron().Add("hubPush", "* * * * *", func() { tick(se.App) }); err != nil {
			return err
		}
		ctx, cancel := context.WithCancel(context.Background())
		go worker(ctx, se.App)
		se.App.OnTerminate().BindFunc(func(e *core.TerminateEvent) error {
			cancel()
			return e.Next()
		})
		return se.Next()
	})
}

// tick is the cron job; errors are logged (a cron job has no caller).
func tick(app core.App) {
	if err := Maintain(app); err != nil {
		app.Logger().Error("push: mantenimiento fallido", slog.String("error", err.Error()))
	}
	if err := Dispatch(app); err != nil {
		app.Logger().Error("push: envío de la bandeja fallido", slog.String("error", err.Error()))
	}
}

// worker sends right after Publish (with a short delay so that a publish in
// a transaction is committed); the cron tick covers anything it misses.
func worker(ctx context.Context, app core.App) {
	r := rt(app)
	for {
		select {
		case <-ctx.Done():
			return
		case <-r.wake:
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(time.Second):
		}
		if err := Dispatch(app); err != nil {
			app.Logger().Error("push: envío de la bandeja fallido", slog.String("error", err.Error()))
		}
	}
}
