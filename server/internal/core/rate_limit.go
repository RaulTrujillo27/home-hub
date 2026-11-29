package core

import (
	"strings"
	"sync"
	"time"

	"github.com/pocketbase/pocketbase/apis"
	"github.com/pocketbase/pocketbase/core"
)

// Per-person limit of the signed-in /api/hub/ routes (#60): the same budget
// the per-IP rule had, but per user, so a family sharing one IP (home wifi)
// does not share it. Anonymous routes keep PocketBase's per-IP rules
// (migrations_rate_limits.go).
const (
	hubUserMaxRequests = 30
	hubUserWindow      = 60 * time.Second
)

// anonymousHubRoutes are limited per IP even with a session.
var anonymousHubRoutes = map[string]bool{"/api/hub/join": true, "/api/hub/access": true}

// userHits is kept in app.Store(), shared by all requests of an app.
type userHits struct {
	mu   sync.Mutex
	hits map[string]counter
}

// limitHubPerUser is a global middleware that runs after the session is
// loaded. It honours the global "rate limits enabled" setting.
func limitHubPerUser(e *core.RequestEvent) error {
	path := e.Request.URL.Path
	if !strings.HasPrefix(path, "/api/hub/") || anonymousHubRoutes[path] ||
		e.Auth == nil || e.Auth.Collection().Name != "users" || !e.App.Settings().RateLimits.Enabled {
		return e.Next()
	}
	h := e.App.Store().GetOrSet("hubUserRateLimit", func() any {
		return &userHits{hits: map[string]counter{}}
	}).(*userHits)
	h.mu.Lock()
	now := time.Now()
	for k, v := range h.hits {
		if now.Sub(v.since) >= hubUserWindow {
			delete(h.hits, k)
		}
	}
	n := bump(h.hits, e.Auth.Id, now)
	h.mu.Unlock()
	if n > hubUserMaxRequests {
		return apis.NewTooManyRequestsError(rateLimitMessage, nil)
	}
	return e.Next()
}
