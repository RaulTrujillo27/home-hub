package notify_test

import (
	"net/http"
	"testing"

	"github.com/pocketbase/pocketbase/tests"

	"github.com/raultrujillo27/home-hub/server/internal/core/coretest"
)

// The three collections have no household (they are the person's): the owner
// matrix replaces the household one (analysis §2 and §4 in #10).

func TestPushSubscriptionsOwnerOnly(t *testing.T) {
	coretest.AssertOwnerOnly(t, coretest.OwnerCase{
		Collection: "push_subscriptions",
		Fields: func(user string) map[string]any {
			p, a := subKeys(t)
			return map[string]any{"endpoint": endpointOf(user, 1), "p256dh": p, "auth": a, "device": "Chrome · Android"}
		},
		ReadOnly: true,
	})
}

func TestPushPreferencesOwnerOnly(t *testing.T) {
	coretest.AssertOwnerOnly(t, coretest.OwnerCase{
		Collection: "push_preferences",
		Fields: func(string) map[string]any {
			return map[string]any{"type": typeEvent, "enabled": false}
		},
		ReadOnly: true,
	})
}

func TestPushDeliveriesOwnerOnly(t *testing.T) {
	coretest.AssertOwnerOnly(t, coretest.OwnerCase{
		Collection: "push_deliveries",
		Fields: func(user string) map[string]any {
			return map[string]any{
				"household": coretest.HouseA, "type": typeEvent, "key": "k-" + user, "status": "pending",
				"payload": map[string]any{"title": "t"}, "count": 1, "not_before": t0, "expires_at": t0.Add(24 * 3600e9),
			}
		},
		BackendOnly: true,
	})
}

// The owner reads her subscriptions without the keys (hidden fields).
func TestPushSubscriptionKeysHidden(t *testing.T) {
	w := routeWorld(t)
	base := "/api/collections/push_subscriptions/records"
	hidden := []string{`"p256dh"`, `"auth"`}
	coretest.Run(t, w.App, []tests.ApiScenario{
		{Name: "list", Method: http.MethodGet, URL: base, Headers: w.Auth(alice), ExpectedStatus: 200,
			ExpectedContent: []string{`"id":"` + coretest.RecordA + `"`, `"endpoint":`}, NotExpectedContent: hidden},
		{Name: "view", Method: http.MethodGet, URL: base + "/" + coretest.RecordA, Headers: w.Auth(alice), ExpectedStatus: 200,
			ExpectedContent: []string{`"id":"` + coretest.RecordA + `"`, `"endpoint":`}, NotExpectedContent: hidden},
	})
}
