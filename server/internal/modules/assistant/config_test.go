package assistant

import (
	"strings"
	"testing"
	"time"
)

// HUB_ASSISTANT_URL is checked at startup: only http, no credentials, no
// path; errors name the variable and never its value.
func TestCheckURL(t *testing.T) {
	good := map[string]string{
		"":                           "",
		"http://assistant-llm:8080":  "http://assistant-llm:8080",
		"http://assistant-llm:8080/": "http://assistant-llm:8080",
		"http://10.0.0.5":            "http://10.0.0.5",
	}
	for raw, want := range good {
		if got, err := checkURL(raw); err != nil || got != want {
			t.Errorf("checkURL(%q) = %q, %v; want %q", raw, got, err, want)
		}
	}
	for _, raw := range []string{
		"https://assistant-llm:8080", "ftp://x", "http://user:pass@assistant-llm:8080", "http://tok@assistant-llm:8080",
		"http://assistant-llm:8080/v1", "http://assistant-llm:8080?x=1", "http://assistant-llm:8080#f",
		"assistant-llm:8080", "http://", "http:///x", "://bad", "http://[::1",
	} {
		_, err := checkURL(raw)
		if err == nil {
			t.Errorf("checkURL(%q) accepted", raw)
			continue
		}
		if !strings.HasPrefix(err.Error(), "HUB_ASSISTANT_URL ") || strings.Contains(err.Error(), "pass") || strings.Contains(err.Error(), "tok@") {
			t.Errorf("checkURL(%q) error = %q", raw, err)
		}
	}
}

func TestOptionsFromEnv(t *testing.T) {
	env := func(vals map[string]string) func(string) string { return func(k string) string { return vals[k] } }
	o, err := OptionsFromEnv(env(nil))
	if err != nil || o.URL != "" || o.Timeout != 0 {
		t.Fatalf("empty env = %+v, %v", o, err)
	}
	for raw, want := range map[string]time.Duration{"90": 90 * time.Second, "90s": 90 * time.Second, "2m": 2 * time.Minute, " 5 ": 5 * time.Second} {
		o, err := OptionsFromEnv(env(map[string]string{"HUB_ASSISTANT_TIMEOUT": raw, "HUB_ASSISTANT_URL": " http://llm:8080 "}))
		if err != nil || o.Timeout != want || o.URL != "http://llm:8080" {
			t.Errorf("timeout %q = %+v, %v", raw, o, err)
		}
	}
	for _, raw := range []string{"0", "4", "11m", "-5", "abc", "1h"} {
		if _, err := OptionsFromEnv(env(map[string]string{"HUB_ASSISTANT_TIMEOUT": raw})); err == nil || !strings.HasPrefix(err.Error(), "HUB_ASSISTANT_TIMEOUT ") {
			t.Errorf("timeout %q accepted (%v)", raw, err)
		}
	}
	// An invalid URL stops the module from registering.
	if _, err := NewService(Options{URL: "https://llm"}); err == nil {
		t.Error("NewService accepted https")
	}
	if err := (Module{Options: &Options{URL: "http://u:p@llm"}}).Register(nil); err == nil {
		t.Error("Register accepted credentials")
	}
}
