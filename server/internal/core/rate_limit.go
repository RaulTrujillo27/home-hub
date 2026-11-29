package core

import (
	"strings"
	"sync"
	"time"

	"github.com/pocketbase/pocketbase/apis"
	"github.com/pocketbase/pocketbase/core"
)

// userLimit is a per-person request budget for a route prefix. Signed-in
// requests count per auth record (users and superusers, #65), so a family
// sharing one IP (home wifi) does not share it. Requests without a session
// keep PocketBase's per-IP rules.
type userLimit struct {
	prefix   string
	storeKey string
	max      int
	window   time.Duration
	// skip: routes under the prefix that are not limited per person.
	skip func(path string) bool
}

var perUserLimits = []userLimit{
	// /api/hub/ (#60): the same budget the per-IP rule had. Anonymous routes
	// keep PocketBase's per-IP rules (migrations_rate_limits.go).
	{prefix: "/api/hub/", storeKey: "hubUserRateLimit", max: 30, window: 60 * time.Second, skip: isAnonymousHubRoute},
	// /api/m/ (#55): module routes. More room than /api/hub/ (lists are
	// edited item by item), still far below PocketBase's per-IP /api/ rule.
	{prefix: "/api/m/", storeKey: "moduleUserRateLimit", max: 120, window: 60 * time.Second},
}

// isAnonymousHubRoute: routes limited per IP even with a session. The single
// source of truth is the list of per-IP rules the migration installs
// (anonymousHubRateLimits in migrations_rate_limits.go), so both cannot drift.
func isAnonymousHubRoute(path string) bool {
	return hasRateLimitLabel(anonymousHubRateLimits, path)
}

// userHits is kept in app.Store(), shared by all requests of an app.
type userHits struct {
	mu   sync.Mutex
	hits map[string]counter
}

// limitPerUser is a global middleware that runs after the session is
// loaded. It honours the global "rate limits enabled" setting.
func limitPerUser(e *core.RequestEvent) error {
	if e.Auth == nil || !e.App.Settings().RateLimits.Enabled {
		return e.Next()
	}
	path := e.Request.URL.Path
	for _, l := range perUserLimits {
		if !strings.HasPrefix(path, l.prefix) || (l.skip != nil && l.skip(path)) {
			continue
		}
		if l.exceeded(e) {
			return apis.NewTooManyRequestsError(rateLimitMessage, nil)
		}
		break
	}
	return e.Next()
}

// exceeded counts one request of e.Auth and reports whether it is over budget.
func (l userLimit) exceeded(e *core.RequestEvent) bool {
	h := e.App.Store().GetOrSet(l.storeKey, func() any {
		return &userHits{hits: map[string]counter{}}
	}).(*userHits)
	h.mu.Lock()
	defer h.mu.Unlock()
	now := time.Now()
	for k, v := range h.hits {
		if now.Sub(v.since) >= l.window {
			delete(h.hits, k)
		}
	}
	return bump(h.hits, e.Auth.Collection().Id+"/"+e.Auth.Id, now) > l.max
}
