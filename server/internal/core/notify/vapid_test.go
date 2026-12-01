package notify_test

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/raultrujillo27/home-hub/server/internal/core/notify"
)

// vapidEnv generates a key pair with WriteVAPIDKeys and returns its env.
func vapidEnv(t testing.TB) map[string]string {
	t.Helper()
	var out bytes.Buffer
	if err := notify.WriteVAPIDKeys(&out); err != nil {
		t.Fatal(err)
	}
	env := map[string]string{"VAPID_SUBJECT": "mailto:admin@example.com"}
	sc := bufio.NewScanner(&out)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			t.Fatalf("unexpected line %q", line)
		}
		env[k] = v
	}
	return env
}

func getenv(env map[string]string) func(string) string {
	return func(k string) string { return env[k] }
}

func newVAPID(t testing.TB) *notify.VAPID {
	t.Helper()
	v, err := notify.LoadVAPID(getenv(vapidEnv(t)))
	if err != nil || v == nil {
		t.Fatalf("load: %v", err)
	}
	return v
}

func TestWriteVAPIDKeysPrintsAValidPair(t *testing.T) {
	env := vapidEnv(t)
	if env["VAPID_PUBLIC_KEY"] == "" || env["VAPID_PRIVATE_KEY"] == "" {
		t.Fatalf("missing keys in %v", env)
	}
	v, err := notify.LoadVAPID(getenv(env))
	if err != nil {
		t.Fatal(err)
	}
	if v.PublicKey != env["VAPID_PUBLIC_KEY"] {
		t.Fatal("public key mismatch")
	}
	if other := vapidEnv(t); other["VAPID_PRIVATE_KEY"] == env["VAPID_PRIVATE_KEY"] {
		t.Fatal("two runs printed the same key")
	}
}

func TestLoadVAPID(t *testing.T) {
	good := vapidEnv(t)
	other := vapidEnv(t)
	private := good["VAPID_PRIVATE_KEY"]
	set := func(kv ...string) map[string]string {
		env := map[string]string{}
		for k, v := range good {
			env[k] = v
		}
		for i := 0; i+1 < len(kv); i += 2 {
			env[kv[i]] = kv[i+1]
		}
		return env
	}

	if v, err := notify.LoadVAPID(getenv(map[string]string{})); v != nil || err != nil {
		t.Fatalf("none: %v %v", v, err)
	}
	// The template ships a subject: alone it does not request push.
	if v, err := notify.LoadVAPID(getenv(map[string]string{"VAPID_SUBJECT": "mailto:admin@example.com"})); v != nil || err != nil {
		t.Fatalf("subject only: %v %v", v, err)
	}
	for _, subject := range []string{"mailto:admin@example.com", "https://hub.example.com", " mailto:admin@example.com "} {
		if _, err := notify.LoadVAPID(getenv(set("VAPID_SUBJECT", subject))); err != nil {
			t.Errorf("subject %q: %v", subject, err)
		}
	}

	for name, tc := range map[string]struct {
		env  map[string]string
		want []string
	}{
		"public only":       {set("VAPID_PRIVATE_KEY", "", "VAPID_SUBJECT", ""), []string{"VAPID_PRIVATE_KEY", "VAPID_SUBJECT"}},
		"private only":      {set("VAPID_PUBLIC_KEY", "", "VAPID_SUBJECT", ""), []string{"VAPID_PUBLIC_KEY", "VAPID_SUBJECT"}},
		"keys, no subject":  {set("VAPID_SUBJECT", ""), []string{"VAPID_SUBJECT"}},
		"public not base64": {set("VAPID_PUBLIC_KEY", "%%%"), []string{"VAPID_PUBLIC_KEY"}},
		"public short":      {set("VAPID_PUBLIC_KEY", base64.RawURLEncoding.EncodeToString([]byte("short"))), []string{"VAPID_PUBLIC_KEY"}},
		"private bad":       {set("VAPID_PRIVATE_KEY", "not-a-key"), []string{"VAPID_PRIVATE_KEY"}},
		"private zero":      {set("VAPID_PRIVATE_KEY", base64.RawURLEncoding.EncodeToString(make([]byte, 32))), []string{"VAPID_PRIVATE_KEY"}},
		"pair mismatch":     {set("VAPID_PUBLIC_KEY", other["VAPID_PUBLIC_KEY"]), []string{"VAPID_PUBLIC_KEY", "VAPID_PRIVATE_KEY"}},
		"subject no scheme": {set("VAPID_SUBJECT", "admin@example.com"), []string{"VAPID_SUBJECT"}},
		"subject http":      {set("VAPID_SUBJECT", "http://hub.example.com"), []string{"VAPID_SUBJECT"}},
		"subject bad email": {set("VAPID_SUBJECT", "mailto:nope"), []string{"VAPID_SUBJECT"}},
	} {
		v, err := notify.LoadVAPID(getenv(tc.env))
		if err == nil || v != nil {
			t.Errorf("%s: expected an error", name)
			continue
		}
		for _, w := range tc.want {
			if !strings.Contains(err.Error(), w) {
				t.Errorf("%s: error %q does not name %s", name, err, w)
			}
		}
		for _, secret := range []string{private, other["VAPID_PRIVATE_KEY"], "not-a-key"} {
			if strings.Contains(err.Error(), secret) {
				t.Errorf("%s: error leaks the private key", name)
			}
		}
	}
}

func TestVAPIDNeverPrintsThePrivateKey(t *testing.T) {
	env := vapidEnv(t)
	v, err := notify.LoadVAPID(getenv(env))
	if err != nil {
		t.Fatal(err)
	}
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{fmt.Sprint(v), fmt.Sprintf("%v %+v %#v %s", v, v, v, v), fmt.Sprint(*v), fmt.Sprintf("%#v", *v), string(b)} {
		if strings.Contains(s, env["VAPID_PRIVATE_KEY"]) {
			t.Fatalf("private key printed: %s", s)
		}
	}
}

func TestApplyVAPIDLogs(t *testing.T) {
	w := newWorld(t)
	env := vapidEnv(t)
	for name, e := range map[string]map[string]string{"enabled": env, "disabled": {}} {
		app := w.App(t)
		var logs bytes.Buffer
		logger := slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
		if err := notify.ApplyVAPID(app, getenv(e), logger); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if logs.Len() == 0 {
			t.Errorf("%s: nothing logged", name)
		}
		if strings.Contains(logs.String(), env["VAPID_PRIVATE_KEY"]) {
			t.Fatalf("%s: private key in logs", name)
		}
		if got := notify.Enabled(app); got != (name == "enabled") {
			t.Errorf("%s: enabled = %v", name, got)
		}
		app.Cleanup()
	}
	app := w.App(t)
	defer app.Cleanup()
	bad := map[string]string{"VAPID_PUBLIC_KEY": env["VAPID_PUBLIC_KEY"], "VAPID_PRIVATE_KEY": "x" + env["VAPID_PRIVATE_KEY"], "VAPID_SUBJECT": "mailto:a@example.com"}
	var logs bytes.Buffer
	err := notify.ApplyVAPID(app, getenv(bad), slog.New(slog.NewTextHandler(&logs, nil)))
	if err == nil {
		t.Fatal("invalid config must stop the server")
	}
	if strings.Contains(err.Error()+logs.String(), env["VAPID_PRIVATE_KEY"]) {
		t.Fatal("private key leaked")
	}
}

// The real sender over a test push service: encrypted body, VAPID header
// with a single "mailto:" subject, TTL/Urgency/Topic, and status mapping.
func TestWebPushSender(t *testing.T) {
	env := vapidEnv(t)
	v, err := notify.LoadVAPID(getenv(env))
	if err != nil {
		t.Fatal(err)
	}
	code := http.StatusCreated
	var got *http.Request
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r.Clone(context.Background())
		w.WriteHeader(code)
	}))
	defer srv.Close()

	p, a := subKeys(t)
	sub := notify.Subscription{Endpoint: srv.URL + "/push/secret-endpoint-id", P256dh: p, Auth: a}
	s := notify.NewWebPushSender(v, srv.Client())
	opts := notify.SendOptions{TTL: time.Hour, Urgency: notify.UrgencyHigh, Topic: "items-a"}
	if err := s.Send(context.Background(), sub, []byte(`{"title":"hola"}`), opts); err != nil {
		t.Fatalf("send: %v", err)
	}
	if got.Header.Get("Content-Encoding") != "aes128gcm" || got.Header.Get("TTL") != "3600" ||
		got.Header.Get("Urgency") != "high" || got.Header.Get("Topic") != "items-a" {
		t.Fatalf("headers = %v", got.Header)
	}
	auth := got.Header.Get("Authorization")
	if !strings.HasPrefix(auth, "vapid t=") || !strings.Contains(auth, "k="+v.PublicKey) {
		t.Fatalf("authorization = %q", auth)
	}
	jwt := strings.TrimPrefix(strings.SplitN(auth, ",", 2)[0], "vapid t=")
	claims, err := base64.RawURLEncoding.DecodeString(strings.Split(jwt, ".")[1])
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(claims), `"sub":"mailto:admin@example.com"`) {
		t.Fatalf("claims = %s", claims)
	}
	if strings.Contains(auth, env["VAPID_PRIVATE_KEY"]) {
		t.Fatal("private key sent")
	}

	for _, c := range []int{404, 410, 429, 500} {
		code = c
		err := s.Send(context.Background(), sub, []byte(`{}`), opts)
		var se *notify.StatusError
		if !errors.As(err, &se) || se.Code != c {
			t.Errorf("%d: err = %v", c, err)
		}
		if err != nil && (strings.Contains(err.Error(), "secret-endpoint-id") || strings.Contains(err.Error(), env["VAPID_PRIVATE_KEY"])) {
			t.Errorf("%d: error leaks the endpoint or the key: %v", c, err)
		}
	}
}

// The default sender goes through safehttp: an allowed host that resolves
// to an internal address is blocked at dial time, and the error does not
// carry the endpoint.
func TestWebPushSenderBlocksInternalDestinations(t *testing.T) {
	v := newVAPID(t)
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		t.Error("internal server reached")
	}))
	defer srv.Close()
	p, a := subKeys(t)
	s := notify.NewSafeWebPushSender(v, func(string) bool { return true })
	err := s.Send(context.Background(), notify.Subscription{Endpoint: srv.URL + "/push/secret-endpoint-id", P256dh: p, Auth: a}, []byte(`{}`), notify.SendOptions{TTL: time.Minute})
	if !isBlocked(err) {
		t.Fatalf("expected a blocked destination, got %v", err)
	}
	if strings.Contains(err.Error(), "secret-endpoint-id") {
		t.Fatalf("error leaks the endpoint: %v", err)
	}
	// And the default allowlist rejects the test host before dialing.
	err = notify.NewWebPushSender(v, nil).Send(context.Background(), notify.Subscription{Endpoint: srv.URL + "/x", P256dh: p, Auth: a}, []byte(`{}`), notify.SendOptions{TTL: time.Minute})
	if !isBlocked(err) {
		t.Fatalf("default allowlist: got %v", err)
	}
}

func TestPushHostAllowlist(t *testing.T) {
	for host, want := range map[string]bool{
		"fcm.googleapis.com":                true,
		"updates.push.services.mozilla.com": true,
		"web.push.apple.com":                true,
		"wns2-db5p.notify.windows.com":      true,
		"googleapis.com":                    false,
		"evil.com":                          false,
		"fcm.googleapis.com.evil.com":       false,
		"push.apple.com.evil.com":           false,
		"evilpush.apple.com":                false,
		"notify.windows.com":                false,
		"127.0.0.1":                         false,
	} {
		if got := notify.PushHostAllowed(host); got != want {
			t.Errorf("%s = %v, want %v", host, got, want)
		}
	}
}
