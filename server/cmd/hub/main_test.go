package main

import (
	"go/parser"
	"go/token"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"
)

// The image must resolve household timezones without the system tzdata
// (#15): main.go embeds it with time/tzdata. Go always falls back to the
// system or GOROOT zoneinfo first, so the import itself is asserted; the CI
// image smoke test runs the binary in a rootfs without zoneinfo.
func TestEmbedsTZData(t *testing.T) {
	f, err := parser.ParseFile(token.NewFileSet(), "main.go", nil, parser.ImportsOnly)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, imp := range f.Imports {
		if p, _ := strconv.Unquote(imp.Path.Value); p == "time/tzdata" {
			found = true
		}
	}
	if !found {
		t.Fatal(`main.go must import _ "time/tzdata"`)
	}
	if _, err := time.LoadLocation("Europe/Madrid"); err != nil {
		t.Fatalf("LoadLocation: %v", err)
	}
}

func TestHealthcheck(t *testing.T) {
	ok := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/health" {
			http.NotFound(w, r)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer ok.Close()
	failing := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer failing.Close()

	if err := healthcheck(ok.URL + "/api/health"); err != nil {
		t.Errorf("healthy server: %v", err)
	}
	if err := healthcheck(failing.URL + "/api/health"); err == nil {
		t.Error("503 must fail")
	}
	closed := httptest.NewServer(http.NotFoundHandler())
	closed.Close()
	if err := healthcheck(closed.URL + "/api/health"); err == nil {
		t.Error("unreachable server must fail")
	}
}

func TestHealthcheckURL(t *testing.T) {
	if got := healthcheckURL([]string{"hub", "healthcheck"}); got != defaultHealthURL {
		t.Errorf("default = %q", got)
	}
	if got := healthcheckURL([]string{"hub", "healthcheck", "http://127.0.0.1:9/api/health"}); got != "http://127.0.0.1:9/api/health" {
		t.Errorf("explicit = %q", got)
	}
}
