package webui_test

import (
	"net/http"
	"testing"
	"testing/fstest"

	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tests"

	"github.com/raultrujillo27/home-hub/server/internal/webui"
)

const (
	noCache   = "no-cache"
	immutable = "public, max-age=31536000, immutable"
)

// site mimics a Vite + vite-plugin-pwa build: hashed files live in assets/.
var site = fstest.MapFS{
	"index.html":            {Data: []byte("<!doctype html><title>index</title>")},
	"sw.js":                 {Data: []byte("// service worker")},
	"manifest.webmanifest":  {Data: []byte(`{"name":"Hub"}`)},
	"registerSW.js":         {Data: []byte("// register")},
	"icons/icon-192.png":    {Data: []byte("png")},
	"assets/index-Bx1a2.js": {Data: []byte("// app")},
}

func cacheControlIs(want string) func(testing.TB, *tests.TestApp, *http.Response) {
	return func(t testing.TB, _ *tests.TestApp, res *http.Response) {
		t.Helper()
		if got := res.Header.Get("Cache-Control"); got != want {
			t.Fatalf("Cache-Control = %q, want %q", got, want)
		}
	}
}

// TestCacheControl covers #59: what must be revalidated so phones notice a new
// version (service worker, index, manifest, SPA fallback) is sent with
// no-cache; only existing hashed assets get a long, immutable cache.
func TestCacheControl(t *testing.T) {
	serve := func(_ testing.TB, _ *tests.TestApp, e *core.ServeEvent) {
		e.Router.GET("/{path...}", webui.Handler(site))
	}
	for _, s := range []tests.ApiScenario{
		{Name: "service worker", URL: "/sw.js", ExpectedStatus: 200, ExpectedContent: []string{"service worker"}, AfterTestFunc: cacheControlIs(noCache)},
		{Name: "root index", URL: "/", ExpectedStatus: 200, ExpectedContent: []string{"<title>index</title>"}, AfterTestFunc: cacheControlIs(noCache)},
		{Name: "index.html redirect", URL: "/index.html", ExpectedStatus: 301, AfterTestFunc: cacheControlIs(noCache)},
		{Name: "manifest", URL: "/manifest.webmanifest", ExpectedStatus: 200, ExpectedContent: []string{`"name":"Hub"`}, AfterTestFunc: cacheControlIs(noCache)},
		{Name: "register script", URL: "/registerSW.js", ExpectedStatus: 200, ExpectedContent: []string{"// register"}, AfterTestFunc: cacheControlIs(noCache)},
		{Name: "unhashed icon", URL: "/icons/icon-192.png", ExpectedStatus: 200, ExpectedContent: []string{"png"}, AfterTestFunc: cacheControlIs(noCache)},
		{Name: "SPA fallback", URL: "/households/abc/settings", ExpectedStatus: 200, ExpectedContent: []string{"<title>index</title>"}, AfterTestFunc: cacheControlIs(noCache)},
		{Name: "hashed asset", URL: "/assets/index-Bx1a2.js", ExpectedStatus: 200, ExpectedContent: []string{"// app"}, AfterTestFunc: cacheControlIs(immutable)},
		// A missing asset falls back to index.html, which must never be cached long.
		{Name: "missing asset falls back to index", URL: "/assets/old-Zz9.js", ExpectedStatus: 200, ExpectedContent: []string{"<title>index</title>"}, AfterTestFunc: cacheControlIs(noCache)},
	} {
		s.Method = http.MethodGet
		s.BeforeTestFunc = serve
		s.Test(t)
	}
}
