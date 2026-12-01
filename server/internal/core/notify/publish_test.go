package notify_test

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/tests"

	"github.com/raultrujillo27/home-hub/server/internal/core/coretest"
	"github.com/raultrujillo27/home-hub/server/internal/core/notify"
)

const (
	alice, bob, carol = coretest.Alice, coretest.Bob, coretest.Carol
	houseA, houseB    = coretest.HouseA, coretest.HouseB
)

func event(house string, recipients ...string) notify.Notice {
	return notify.Notice{
		Household: house, Type: typeEvent, Recipients: recipients, Key: "event:1",
		Title: "Casa · Nuevo evento", Body: "Cena · jue 4 dic, 18:00", URL: "/h/" + house + "/calendar",
	}
}

func deleteSubs(t testing.TB, app *tests.TestApp, user string) {
	t.Helper()
	rs, err := app.FindAllRecords("push_subscriptions", dbx.HashExp{"user": user})
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range rs {
		if err := app.Delete(r); err != nil {
			t.Fatal(err)
		}
	}
}

func TestPublishFiltersRecipientsByMembership(t *testing.T) {
	app, f, _ := pushApp(t, newWorld(t))
	for _, u := range []string{alice, bob, carol} {
		saveSub(t, app, u, endpointOf(u, 1))
	}
	// Bob is not a member of A.
	mustPublish(t, app, event(houseA, alice, bob, carol))
	if n := len(deliveries(t, app, bob)); n != 0 {
		t.Fatalf("bob (other house) got %d deliveries", n)
	}
	if len(deliveries(t, app, alice)) != 1 || len(deliveries(t, app, carol)) != 1 {
		t.Fatal("members of A must get one delivery each")
	}
	mustDispatch(t, app)
	for _, s := range f.all() {
		if strings.Contains(s.Endpoint, bob) {
			t.Fatal("bob received a notice of house A")
		}
	}
	if len(f.all()) != 2 {
		t.Fatalf("sends = %d, want 2", len(f.all()))
	}
}

func TestPublishTrapUserGetsNothingFromOtherHouse(t *testing.T) {
	app, f, _ := pushApp(t, newWorld(t))
	saveSub(t, app, carol, endpointOf(carol, 1))
	saveSub(t, app, bob, endpointOf(bob, 1))
	// Carol is a member of A and C, not of B.
	mustPublish(t, app, event(houseB, bob, carol, alice))
	if n := len(deliveries(t, app, carol)) + len(deliveries(t, app, alice)); n != 0 {
		t.Fatalf("members of A/C got %d deliveries of B", n)
	}
	mustDispatch(t, app)
	if got := f.all(); len(got) != 1 || got[0].Endpoint != endpointOf(bob, 1) {
		t.Fatalf("sends = %+v, want only bob's", got)
	}
}

func TestPublishSkipsActor(t *testing.T) {
	app, _, _ := pushApp(t, newWorld(t))
	n := event(houseA, alice, carol)
	n.Actor = alice
	mustPublish(t, app, n)
	if len(deliveries(t, app, alice)) != 0 {
		t.Fatal("the actor got her own notice")
	}
	onlyDelivery(t, app, carol)
}

func TestPublishIsIdempotent(t *testing.T) {
	app, f, c := pushApp(t, newWorld(t))
	saveSub(t, app, carol, endpointOf(carol, 1))
	mustPublish(t, app, event(houseA, carol))
	mustPublish(t, app, event(houseA, carol))
	onlyDelivery(t, app, carol)
	mustDispatch(t, app)
	c.Add(time.Minute)
	mustPublish(t, app, event(houseA, carol))
	mustDispatch(t, app)
	if len(f.all()) != 1 {
		t.Fatalf("sends = %d, want 1", len(f.all()))
	}
	if d := onlyDelivery(t, app, carol); d.GetString("status") != notify.StatusSent || d.GetDateTime("sent_at").IsZero() {
		t.Fatalf("status = %s", d.GetString("status"))
	}
}

func TestPublishSkippedWhenModuleDisabledOrPreferenceOff(t *testing.T) {
	app, f, _ := pushApp(t, newWorld(t))
	saveSub(t, app, alice, endpointOf(alice, 1))
	saveSub(t, app, carol, endpointOf(carol, 1))
	setPref(t, app, carol, typeEvent, false)
	mustPublish(t, app, event(houseA, alice, carol))
	if s := onlyDelivery(t, app, carol).GetString("status"); s != notify.StatusSkipped {
		t.Fatalf("carol (preference off) = %s, want skipped", s)
	}
	setModule(t, app, houseA, "testmod", false)
	n := event(houseA, alice)
	n.Key = "event:2"
	mustPublish(t, app, n)
	for _, d := range deliveries(t, app, alice) {
		if d.GetString("key") == "event:2" && d.GetString("status") != notify.StatusSkipped {
			t.Fatalf("module disabled: status = %s, want skipped", d.GetString("status"))
		}
	}
	// A type that is off by default is skipped too.
	setModule(t, app, houseA, "testmod", true)
	q := event(houseA, alice)
	q.Type, q.Key, q.Title = typeQuiet, "quiet:1", "quiet"
	mustPublish(t, app, q)
	mustDispatch(t, app)
	for _, s := range f.all() {
		if s.Endpoint == endpointOf(carol, 1) || strings.Contains(s.Payload, "quiet") {
			t.Fatalf("unexpected send %+v", s)
		}
	}
	if len(f.all()) != 1 {
		t.Fatalf("sends = %d, want 1 (alice, event:1)", len(f.all()))
	}
}

func TestDispatchRechecksBeforeSending(t *testing.T) {
	for name, change := range map[string]func(t *testing.T, c *clock, app *tests.TestApp){
		"left the household": func(t *testing.T, _ *clock, app *tests.TestApp) {
			r, err := app.FindRecordById("memberships", coretest.MembershipCarolA)
			if err != nil {
				t.Fatal(err)
			}
			if err := app.Delete(r); err != nil {
				t.Fatal(err)
			}
		},
		"module disabled":  func(t *testing.T, _ *clock, app *tests.TestApp) { setModule(t, app, houseA, "testmod", false) },
		"preference off":   func(t *testing.T, _ *clock, app *tests.TestApp) { setPref(t, app, carol, typeEvent, false) },
		"expired":          func(_ *testing.T, c *clock, _ *tests.TestApp) { c.Add(25 * time.Hour) },
		"no subscriptions": func(t *testing.T, _ *clock, app *tests.TestApp) { deleteSubs(t, app, carol) },
	} {
		t.Run(name, func(t *testing.T) {
			app, f, c := pushApp(t, newWorld(t))
			saveSub(t, app, carol, endpointOf(carol, 1))
			mustPublish(t, app, event(houseA, carol))
			change(t, c, app)
			mustDispatch(t, app)
			if len(f.all()) != 0 {
				t.Fatalf("sent %d", len(f.all()))
			}
			if s := onlyDelivery(t, app, carol).GetString("status"); s != notify.StatusSkipped {
				t.Fatalf("status = %s, want skipped", s)
			}
		})
	}
}

func TestDispatchPushServiceResponses(t *testing.T) {
	w := newWorld(t)
	for _, tc := range []struct {
		code      int
		status    string
		subExists bool
	}{
		{201, notify.StatusSent, true},
		{404, notify.StatusFailed, false},
		{410, notify.StatusFailed, false},
		{413, notify.StatusFailed, true},
		{400, notify.StatusFailed, true},
		{403, notify.StatusFailed, true},
	} {
		app, f, _ := pushApp(t, w)
		f.status = func(string) int { return tc.code }
		sub := saveSub(t, app, carol, endpointOf(carol, 1))
		mustPublish(t, app, event(houseA, carol))
		mustDispatch(t, app)
		d := onlyDelivery(t, app, carol)
		if d.GetString("status") != tc.status {
			t.Errorf("%d: status = %s, want %s", tc.code, d.GetString("status"), tc.status)
		}
		s, err := app.FindRecordById("push_subscriptions", sub.Id)
		if (err == nil) != tc.subExists {
			t.Errorf("%d: subscription exists = %v, want %v", tc.code, err == nil, tc.subExists)
		}
		if tc.code == 201 && s.GetDateTime("last_ok").IsZero() {
			t.Error("201 must update last_ok")
		}
		if len(f.all()) != 1 {
			t.Errorf("%d: sends = %d, want 1", tc.code, len(f.all()))
		}
	}
}

func TestDispatchOneDeviceGoneOtherOK(t *testing.T) {
	app, f, _ := pushApp(t, newWorld(t))
	f.status = func(e string) int {
		if e == endpointOf(carol, 1) {
			return 410
		}
		return 201
	}
	gone := saveSub(t, app, carol, endpointOf(carol, 1))
	saveSub(t, app, carol, endpointOf(carol, 2))
	mustPublish(t, app, event(houseA, carol))
	mustDispatch(t, app)
	if s := onlyDelivery(t, app, carol).GetString("status"); s != notify.StatusSent {
		t.Fatalf("status = %s", s)
	}
	if _, err := app.FindRecordById("push_subscriptions", gone.Id); err == nil {
		t.Fatal("410 subscription not deleted")
	}
}

func TestDispatchRetriesAtMostThreeTimes(t *testing.T) {
	w := newWorld(t)
	for _, code := range []int{429, 500, 503} {
		app, f, c := pushApp(t, w)
		f.status = func(string) int { return code }
		saveSub(t, app, carol, endpointOf(carol, 1))
		mustPublish(t, app, event(houseA, carol))
		for i := 0; i < 10; i++ {
			mustDispatch(t, app)
			c.Add(5 * time.Minute)
		}
		if len(f.all()) != 3 {
			t.Errorf("%d: sends = %d, want 3", code, len(f.all()))
		}
		d := onlyDelivery(t, app, carol)
		if d.GetString("status") != notify.StatusFailed || d.GetInt("attempts") != 3 {
			t.Errorf("%d: status %s attempts %d", code, d.GetString("status"), d.GetInt("attempts"))
		}
	}
}

func TestDispatchRetryStopsAtExpiry(t *testing.T) {
	app, f, c := pushApp(t, newWorld(t))
	f.status = func(string) int { return 500 }
	saveSub(t, app, carol, endpointOf(carol, 1))
	n := event(houseA, carol)
	n.ExpiresAt = t0.Add(90 * time.Second)
	mustPublish(t, app, n)
	for i := 0; i < 10; i++ {
		mustDispatch(t, app)
		c.Add(time.Minute)
	}
	if len(f.all()) >= 3 {
		t.Fatalf("sends = %d: retried past expiry", len(f.all()))
	}
	if s := onlyDelivery(t, app, carol).GetString("status"); s == notify.StatusPending || s == notify.StatusSent {
		t.Fatalf("status = %s", s)
	}
}

func TestRestartMidSendDoesNotDuplicate(t *testing.T) {
	app, f, c := pushApp(t, newWorld(t))
	saveSub(t, app, carol, endpointOf(carol, 1))
	mustPublish(t, app, event(houseA, carol))
	// A crash right after claiming: the row stays in "sending".
	d := onlyDelivery(t, app, carol)
	d.Set("status", notify.StatusSending)
	if err := app.Save(d); err != nil {
		t.Fatal(err)
	}
	mustDispatch(t, app)
	c.Add(6 * time.Minute)
	mustDispatch(t, app)
	c.Add(time.Minute)
	mustDispatch(t, app)
	if len(f.all()) != 0 {
		t.Fatalf("sent %d after a restart", len(f.all()))
	}
	if s := onlyDelivery(t, app, carol).GetString("status"); s != notify.StatusFailed {
		t.Fatalf("stale sending = %s, want failed", s)
	}
}

func TestDispatchHonoursNotBefore(t *testing.T) {
	app, f, c := pushApp(t, newWorld(t))
	saveSub(t, app, carol, endpointOf(carol, 1))
	n := event(houseA, carol)
	n.NotBefore = t0.Add(10 * time.Minute)
	n.Urgency = notify.UrgencyHigh
	mustPublish(t, app, n)
	mustDispatch(t, app)
	if len(f.all()) != 0 {
		t.Fatal("sent before not_before")
	}
	c.Add(10 * time.Minute)
	mustDispatch(t, app)
	if len(f.all()) != 1 {
		t.Fatalf("sends = %d", len(f.all()))
	}
	got := f.all()[0]
	var p map[string]any
	if err := json.Unmarshal([]byte(got.Payload), &p); err != nil {
		t.Fatal(err)
	}
	if p["title"] != "Casa · Nuevo evento" || p["url"] != "/h/"+houseA+"/calendar" {
		t.Fatalf("payload = %v", p)
	}
	if got.Opts.Urgency != notify.UrgencyHigh || got.Opts.TTL <= 0 || got.Opts.TTL > 24*time.Hour {
		t.Fatalf("options = %+v", got.Opts)
	}
}

func TestDispatchSkipsDisallowedEndpoint(t *testing.T) {
	app, f, _ := pushApp(t, newWorld(t))
	for _, e := range []string{"https://evil.example.com/push/1", "https://fcm.googleapis.com:8443/fcm/send/x"} {
		saveSub(t, app, carol, e)
	}
	mustPublish(t, app, event(houseA, carol))
	mustDispatch(t, app)
	if len(f.all()) != 0 {
		t.Fatal("sent to an endpoint outside the allowlist")
	}
	if s := onlyDelivery(t, app, carol).GetString("status"); s != notify.StatusFailed {
		t.Fatalf("status = %s, want failed", s)
	}
}

func TestPruneOldDeliveries(t *testing.T) {
	app, _, c := pushApp(t, newWorld(t))
	mustPublish(t, app, event(houseA, carol))
	mustDispatch(t, app) // finished: skipped (carol has no devices)
	c.Add(31 * 24 * time.Hour)
	n := event(houseA, carol)
	n.Key = "event:new"
	mustPublish(t, app, n)
	if err := notify.Maintain(app); err != nil {
		t.Fatal(err)
	}
	if d := onlyDelivery(t, app, carol); d.GetString("key") != "event:new" {
		t.Fatalf("kept %s", d.GetString("key"))
	}
}

func TestPublishValidation(t *testing.T) {
	app, _, _ := pushApp(t, newWorld(t))
	for name, n := range map[string]notify.Notice{
		"unknown type":    {Household: houseA, Type: "testmod.nope", Recipients: []string{carol}, Key: "k", Title: "t", URL: "/"},
		"no household":    {Type: typeEvent, Recipients: []string{carol}, Key: "k", Title: "t", URL: "/"},
		"no key":          {Household: houseA, Type: typeEvent, Recipients: []string{carol}, Title: "t", URL: "/"},
		"absolute url":    {Household: houseA, Type: typeEvent, Recipients: []string{carol}, Key: "k", Title: "t", URL: "https://evil.example"},
		"protocol url":    {Household: houseA, Type: typeEvent, Recipients: []string{carol}, Key: "k", Title: "t", URL: "//evil.example"},
		"backslash url":   {Household: houseA, Type: typeEvent, Recipients: []string{carol}, Key: "k", Title: "t", URL: "/\\evil.example"},
		"no title":        {Household: houseA, Type: typeEvent, Recipients: []string{carol}, Key: "k", URL: "/"},
		"group no format": {Household: houseA, Type: typeEvent, Recipients: []string{carol}, Group: "g", Count: 1, URL: "/"},
		"bad topic":       {Household: houseA, Type: typeEvent, Recipients: []string{carol}, Key: "k", Title: "t", URL: "/", Topic: "no spaces allowed"},
		"huge payload":    {Household: houseA, Type: typeEvent, Recipients: []string{carol}, Key: "k", Title: "t", Body: "x", URL: "/" + strings.Repeat("a", 4000)},
	} {
		if err := notify.Publish(app, n); err == nil {
			t.Errorf("%s: expected an error", name)
		}
	}
	if len(deliveries(t, app, carol)) != 0 {
		t.Fatal("invalid notices created deliveries")
	}
}

func TestPublishTruncatesTitle(t *testing.T) {
	app, f, _ := pushApp(t, newWorld(t))
	saveSub(t, app, carol, endpointOf(carol, 1))
	n := event(houseA, carol)
	n.Title = strings.Repeat("á", 200)
	mustPublish(t, app, n)
	mustDispatch(t, app)
	var p map[string]string
	if err := json.Unmarshal([]byte(f.all()[0].Payload), &p); err != nil {
		t.Fatal(err)
	}
	if got := len([]rune(p["title"])); got != 80 {
		t.Fatalf("title runes = %d, want 80", got)
	}
}

func TestPublishWithoutPushIsNoop(t *testing.T) {
	w := newWorld(t)
	app := w.App(t)
	defer app.Cleanup()
	mustPublish(t, app, event(houseA, carol))
	if len(deliveries(t, app, carol)) != 0 {
		t.Fatal("push disabled but a delivery was queued")
	}
}

func TestRegisterTypeValidation(t *testing.T) {
	app, _, _ := pushApp(t, newWorld(t))
	for name, ty := range map[string]notify.Type{
		"duplicate":        {ID: typeEvent, Module: "testmod", Label: "x"},
		"prefix mismatch":  {ID: "other.x", Module: "testmod", Label: "x"},
		"no label":         {ID: "testmod.nolabel", Module: "testmod"},
		"bad id":           {ID: "testmod.Bad Id", Module: "testmod", Label: "x"},
		"no module prefix": {ID: "testmod", Module: "testmod", Label: "x"},
	} {
		if err := notify.RegisterType(app, ty); err == nil {
			t.Errorf("%s: expected an error", name)
		}
	}
}

func TestHouseholdsWithModule(t *testing.T) {
	app, _, _ := pushApp(t, newWorld(t))
	setModule(t, app, houseB, "testmod", false)
	got, err := notify.HouseholdsWithModule(app, "testmod")
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(got, []string{houseA, coretest.HouseC}) {
		t.Fatalf("got %v", got)
	}
}

// Grouped notices (shopping-like): a calm of 2 min, at most one every 30 min
// per person and group, and each person counts only what the others added.
func TestGroupedNotices(t *testing.T) {
	app, f, c := pushApp(t, newWorld(t))
	saveSub(t, app, alice, endpointOf(alice, 1))
	saveSub(t, app, carol, endpointOf(carol, 1))
	add := func(actor string) {
		t.Helper()
		mustPublish(t, app, notify.Notice{
			Household: houseA, Type: typeItems, Recipients: []string{alice, carol}, Actor: actor,
			Group: "items:" + houseA, Count: 1, URL: "/h/" + houseA + "/shopping", Tag: "items-" + houseA,
			Topic: "items-a", ExpiresAt: c.Now().Add(2 * time.Hour),
		})
	}
	add(carol)
	c.Add(30 * time.Second)
	add(carol)
	c.Add(30 * time.Second)
	add(alice)
	c.Add(30 * time.Second)
	mustDispatch(t, app) // calm: the last change was 30 s ago
	if len(f.all()) != 0 {
		t.Fatal("sent during the calm period")
	}
	c.Add(2 * time.Minute)
	mustDispatch(t, app)
	if len(f.all()) != 2 {
		t.Fatalf("sends = %d, want 2 (one per person)", len(f.all()))
	}
	byEndpoint := map[string]string{}
	for _, s := range f.all() {
		byEndpoint[s.Endpoint] = s.Payload
	}
	if p := byEndpoint[endpointOf(alice, 1)]; !strings.Contains(p, carol+" han añadido 2 cosas") {
		t.Fatalf("alice payload = %s", p)
	}
	if p := byEndpoint[endpointOf(carol, 1)]; !strings.Contains(p, alice+" han añadido 1 cosas") {
		t.Fatalf("carol payload = %s", p)
	}
	if f.all()[0].Opts.Topic != "items-a" {
		t.Fatalf("topic = %q", f.all()[0].Opts.Topic)
	}

	// The next add waits for the 30 min cap since the last send.
	c.Add(5 * time.Minute)
	add(carol)
	c.Add(5 * time.Minute)
	mustDispatch(t, app)
	if len(f.all()) != 2 {
		t.Fatal("sent twice within 30 min")
	}
	c.Add(25 * time.Minute)
	mustDispatch(t, app)
	if len(f.all()) != 3 || f.all()[2].Endpoint != endpointOf(alice, 1) {
		t.Fatalf("sends = %+v", f.all())
	}
	if !strings.Contains(f.all()[2].Payload, carol+" han añadido 1 cosas") {
		t.Fatalf("third payload = %s", f.all()[2].Payload)
	}
}

// A grouped notice for someone outside the household is dropped too.
func TestGroupedNoticeFiltersMembership(t *testing.T) {
	app, _, _ := pushApp(t, newWorld(t))
	mustPublish(t, app, notify.Notice{
		Household: houseA, Type: typeItems, Recipients: []string{bob, carol}, Actor: alice,
		Group: "items:" + houseA, Count: 3, URL: "/",
	})
	if len(deliveries(t, app, bob)) != 0 {
		t.Fatal("bob got a grouped notice of A")
	}
	if d := onlyDelivery(t, app, carol); d.GetInt("count") != 3 {
		t.Fatalf("count = %d", d.GetInt("count"))
	}
}

// The same Group string in two households never merges: Carol (A and C)
// gets one pending row per household, and losing one household drops only
// that one.
func TestGroupedNoticesArePerHousehold(t *testing.T) {
	for _, lose := range []string{"membership", "module"} {
		t.Run(lose, func(t *testing.T) {
			app, f, c := pushApp(t, newWorld(t))
			saveSub(t, app, carol, endpointOf(carol, 1))
			add := func(house, actor string, n int) {
				t.Helper()
				mustPublish(t, app, notify.Notice{
					Household: house, Type: typeItems, Recipients: []string{carol}, Actor: actor,
					Group: "items", Count: n, URL: "/", ExpiresAt: c.Now().Add(2 * time.Hour),
				})
			}
			add(houseA, alice, 2)
			add(coretest.HouseC, "", 5)
			rows := deliveries(t, app, carol)
			if len(rows) != 2 {
				t.Fatalf("pending rows = %d, want 2 (one per household)", len(rows))
			}
			for _, r := range rows {
				want := map[string]int{houseA: 2, coretest.HouseC: 5}[r.GetString("household")]
				if r.GetInt("count") != want {
					t.Fatalf("%s: count = %d, want %d (merged across households)", r.GetString("household"), r.GetInt("count"), want)
				}
			}
			if lose == "membership" {
				r, err := app.FindRecordById("memberships", coretest.MembershipCarolC)
				if err != nil {
					t.Fatal(err)
				}
				if err := app.Delete(r); err != nil {
					t.Fatal(err)
				}
			} else {
				setModule(t, app, coretest.HouseC, "testmod", false)
			}
			c.Add(3 * time.Minute)
			mustDispatch(t, app)
			if len(f.all()) != 1 || !strings.Contains(f.all()[0].Payload, alice+" han añadido 2 cosas") {
				t.Fatalf("sends = %+v, want only A's", f.all())
			}
			for _, r := range deliveries(t, app, carol) {
				want := map[string]string{houseA: notify.StatusSent, coretest.HouseC: notify.StatusSkipped}[r.GetString("household")]
				if r.GetString("status") != want {
					t.Fatalf("%s: status = %s, want %s", r.GetString("household"), r.GetString("status"), want)
				}
			}
		})
	}
}

// The prune keeps pending deliveries however old they are.
func TestPruneKeepsPending(t *testing.T) {
	app, _, c := pushApp(t, newWorld(t))
	n := event(houseA, carol)
	n.NotBefore = t0.Add(40 * 24 * time.Hour)
	n.ExpiresAt = t0.Add(41 * 24 * time.Hour)
	mustPublish(t, app, n)
	c.Add(31 * 24 * time.Hour)
	if err := notify.Maintain(app); err != nil {
		t.Fatal(err)
	}
	if d := onlyDelivery(t, app, carol); d.GetString("status") != notify.StatusPending {
		t.Fatalf("status = %s", d.GetString("status"))
	}
}
