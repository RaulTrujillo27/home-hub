package core_test

import (
	"fmt"
	"net/http"
	"testing"

	"github.com/pocketbase/pocketbase/tests"

	"github.com/raultrujillo27/home-hub/server/internal/core/coretest"
)

const tooMany = "Demasiadas peticiones"

// hubCall runs one request against a shared app from the given client IP.
func hubCall(t *testing.T, factory func(testing.TB) *tests.TestApp, name, method, url string, body map[string]any, headers map[string]string, ip string, status int, content string) {
	t.Helper()
	h := map[string]string{"X-Forwarded-For": ip}
	for k, v := range headers {
		h[k] = v
	}
	s := tests.ApiScenario{
		Name: name, Method: method, URL: url, Headers: h, ExpectedStatus: status, ExpectedContent: []string{content},
		BeforeTestFunc: trustForwardedFor, TestAppFactory: factory, DisableTestAppCleanup: true,
	}
	if body != nil {
		s.Body = coretest.Body(t, body)
	}
	s.Test(t)
}

// TestHubRateLimitPerUser covers #60: with a session, /api/hub/* is limited
// per person (30 req / 60 s), so a family behind one IP does not share it.
func TestHubRateLimitPerUser(t *testing.T) {
	w := coretest.NewWorld(t, nil)
	factory := sharedApp(t, w)
	const ip = "10.0.8.1"
	url := householdsURL + "/" + coretest.HouseA + "/modules"
	for i := 1; i <= 30; i++ {
		hubCall(t, factory, fmt.Sprintf("alice %d", i), http.MethodGet, url, nil, w.Auth(coretest.Alice), ip, 200, `"items"`)
	}
	hubCall(t, factory, "alice over her limit", http.MethodGet, url, nil, w.Auth(coretest.Alice), ip, 429, tooMany)
	hubCall(t, factory, "alice from another IP is still limited", http.MethodGet, url, nil, w.Auth(coretest.Alice), "10.0.8.2", 429, tooMany)
	hubCall(t, factory, "carol on the same IP is not", http.MethodGet, url, nil, w.Auth(coretest.Carol), ip, 200, `"items"`)
	hubCall(t, factory, "a guest on the same IP is not", http.MethodPost, joinURL, joinData("bad-code", "x@example.test", "X"), nil, ip, 400, invalidCode)
}

// TestHubRateLimitAnonymousPerIP covers #60: the anonymous routes (join,
// emergency access) stay limited per IP, even when called with a session,
// and exhausting them does not block the IP's signed-in users elsewhere.
func TestHubRateLimitAnonymousPerIP(t *testing.T) {
	w := coretest.NewWorld(t, nil)
	factory := sharedApp(t, w)
	const ip = "10.0.9.1"
	join := joinData("bad-code", "x@example.test", "X")
	for i := 1; i <= 30; i++ {
		hubCall(t, factory, fmt.Sprintf("join %d", i), http.MethodPost, joinURL, join, nil, ip, 400, invalidCode)
	}
	hubCall(t, factory, "join over the IP limit", http.MethodPost, joinURL, join, nil, ip, 429, tooMany)
	hubCall(t, factory, "join with a session, same IP", http.MethodPost, joinURL, join, w.Auth(coretest.Alice), ip, 429, tooMany)
	hubCall(t, factory, "join from another IP", http.MethodPost, joinURL, join, nil, "10.0.9.2", 400, invalidCode)
	hubCall(t, factory, "signed-in route, same IP", http.MethodGet, householdsURL+"/"+coretest.HouseA+"/modules", nil, w.Auth(coretest.Alice), ip, 200, `"items"`)

	for i := 1; i <= 30; i++ {
		hubCall(t, factory, fmt.Sprintf("access %d", i), http.MethodPost, "/api/hub/access", map[string]any{"token": "bad"}, nil, "10.0.9.3", 400, "")
	}
	hubCall(t, factory, "access over the IP limit", http.MethodPost, "/api/hub/access", map[string]any{"token": "bad"}, nil, "10.0.9.3", 429, tooMany)
}

// TestHubRateLimitSuperuser covers #65: a superuser session (any auth record,
// not only users) also counts against the per-person /api/hub/ limit.
func TestHubRateLimitSuperuser(t *testing.T) {
	w, suToken := newAdminWorld(t)
	factory := sharedApp(t, w)
	const ip = "10.0.10.1"
	su := map[string]string{"Authorization": suToken}
	for i := 1; i <= 30; i++ {
		hubCall(t, factory, fmt.Sprintf("superuser %d", i), http.MethodGet, adminUsersURL, nil, su, ip, 401, `"data":{}`)
	}
	hubCall(t, factory, "superuser over the limit", http.MethodGet, adminUsersURL, nil, su, ip, 429, tooMany)
	hubCall(t, factory, "a user on the same IP is not", http.MethodGet, householdsURL+"/"+coretest.HouseA+"/modules", nil, w.Auth(coretest.Alice), ip, 200, `"items"`)
}
