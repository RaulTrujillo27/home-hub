package safehttp

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
)

func TestIsBlockedIP(t *testing.T) {
	cases := map[string]bool{
		"127.0.0.1":            true,
		"::1":                  true,
		"10.1.2.3":             true,
		"172.16.0.1":           true,
		"192.168.1.1":          true,
		"169.254.169.254":      true, // cloud metadata
		"100.100.100.100":      true, // Tailscale / CGNAT
		"0.0.0.0":              true,
		"::":                   true,
		"fc00::1":              true,
		"fe80::1":              true,
		"::ffff:127.0.0.1":     true, // IPv4-mapped loopback
		"::ffff:10.0.0.1":      true,
		"64:ff9b::a00:1":       true, // NAT64 to 10.0.0.1
		"224.0.0.1":            true,
		"255.255.255.255":      true,
		"8.8.8.8":              false,
		"1.1.1.1":              false,
		"2606:4700:4700::1111": false,
	}
	for ip, want := range cases {
		if got := isBlockedIP(netip.MustParseAddr(ip)); got != want {
			t.Errorf("isBlockedIP(%s) = %v, want %v", ip, got, want)
		}
	}
}

func TestGetBlocksLoopback(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("secret"))
	}))
	defer srv.Close()

	_, err := New(Options{}).Get(context.Background(), srv.URL)
	if !errors.Is(err, ErrBlockedDestination) {
		t.Fatalf("expected ErrBlockedDestination, got %v", err)
	}
}

func TestGetBlocksLocalhostName(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {}))
	defer srv.Close()

	u := strings.Replace(srv.URL, "127.0.0.1", "localhost", 1)
	_, err := New(Options{}).Get(context.Background(), u)
	if !errors.Is(err, ErrBlockedDestination) {
		t.Fatalf("expected ErrBlockedDestination, got %v", err)
	}
}

func TestGetBlocksSchemes(t *testing.T) {
	for _, u := range []string{"file:///etc/passwd", "ftp://example.com/x", "gopher://example.com", "javascript:alert(1)"} {
		_, err := New(Options{}).Get(context.Background(), u)
		if !errors.Is(err, ErrBlockedScheme) {
			t.Errorf("%s: expected ErrBlockedScheme, got %v", u, err)
		}
	}
}

// allowOnly returns options that whitelist exactly one test server.
func allowOnly(t *testing.T, srv *httptest.Server, o Options) Options {
	t.Helper()
	allowed := netip.MustParseAddrPort(srv.Listener.Addr().String())
	o.allowAddr = func(ap netip.AddrPort) bool { return ap == allowed }
	return o
}

func TestGetBlocksRedirectToInternal(t *testing.T) {
	internal := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("internal"))
	}))
	defer internal.Close()

	public := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, internal.URL, http.StatusFound)
	}))
	defer public.Close()

	_, err := New(allowOnly(t, public, Options{})).Get(context.Background(), public.URL)
	if !errors.Is(err, ErrBlockedDestination) {
		t.Fatalf("expected ErrBlockedDestination, got %v", err)
	}
}

func TestGetBlocksRedirectToFileScheme(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "file:///etc/passwd", http.StatusFound)
	}))
	defer srv.Close()

	_, err := New(allowOnly(t, srv, Options{})).Get(context.Background(), srv.URL)
	if !errors.Is(err, ErrBlockedScheme) {
		t.Fatalf("expected ErrBlockedScheme, got %v", err)
	}
}

func TestGetRedirectLimit(t *testing.T) {
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, srv.URL+"/again", http.StatusFound)
	}))
	defer srv.Close()

	_, err := New(allowOnly(t, srv, Options{MaxRedirects: 3})).Get(context.Background(), srv.URL)
	if !errors.Is(err, ErrTooManyRedirects) {
		t.Fatalf("expected ErrTooManyRedirects, got %v", err)
	}
}

func TestGetSizeLimit(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		// No Content-Length (streamed) to exercise the reader limit.
		w.Header().Set("Transfer-Encoding", "chunked")
		_, _ = w.Write([]byte(strings.Repeat("a", 2048)))
	}))
	defer srv.Close()

	_, err := New(allowOnly(t, srv, Options{MaxBytes: 1024})).Get(context.Background(), srv.URL)
	if !errors.Is(err, ErrResponseTooLarge) {
		t.Fatalf("expected ErrResponseTooLarge, got %v", err)
	}
}

func TestGetOK(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("User-Agent") == "" {
			t.Error("missing User-Agent")
		}
		_, _ = w.Write([]byte("hola"))
	}))
	defer srv.Close()

	body, err := New(allowOnly(t, srv, Options{})).Get(context.Background(), srv.URL)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if string(body) != "hola" {
		t.Fatalf("body = %q", body)
	}
}

func TestGetNon2xx(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()

	if _, err := New(allowOnly(t, srv, Options{})).Get(context.Background(), srv.URL); err == nil {
		t.Fatal("expected error for 404")
	}
}

func newPost(t *testing.T, rawURL string) *http.Request {
	t.Helper()
	req, err := http.NewRequestWithContext(context.Background(), http.MethodPost, rawURL, strings.NewReader("payload"))
	if err != nil {
		t.Fatal(err)
	}
	return req
}

func TestDoBlocksLoopback(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		t.Error("request reached the internal server")
	}))
	defer srv.Close()

	_, err := New(Options{}).Do(newPost(t, srv.URL))
	if !errors.Is(err, ErrBlockedDestination) {
		t.Fatalf("expected ErrBlockedDestination, got %v", err)
	}
}

func TestDoBlocksSchemes(t *testing.T) {
	for _, u := range []string{"file:///etc/passwd", "ftp://example.com/x"} {
		req, err := http.NewRequest(http.MethodPost, u, nil)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := New(Options{}).Do(req); !errors.Is(err, ErrBlockedScheme) {
			t.Errorf("%s: expected ErrBlockedScheme, got %v", u, err)
		}
	}
}

func TestDoHTTPSOnly(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		t.Error("plain http request was sent")
	}))
	defer srv.Close()

	_, err := New(allowOnly(t, srv, Options{HTTPSOnly: true})).Do(newPost(t, srv.URL))
	if !errors.Is(err, ErrBlockedScheme) {
		t.Fatalf("expected ErrBlockedScheme, got %v", err)
	}
}

func TestDoAllowHost(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		t.Error("request to a host outside the list was sent")
	}))
	defer srv.Close()

	o := allowOnly(t, srv, Options{AllowHost: func(host string) bool { return host == "push.example.com" }})
	_, err := New(o).Do(newPost(t, srv.URL))
	if !errors.Is(err, ErrBlockedDestination) {
		t.Fatalf("expected ErrBlockedDestination, got %v", err)
	}
}

func TestDoBlocksRedirectOutsideAllowHost(t *testing.T) {
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		t.Error("redirect target outside the list was reached")
	}))
	defer other.Close()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, strings.Replace(other.URL, "127.0.0.1", "localhost", 1), http.StatusTemporaryRedirect)
	}))
	defer srv.Close()

	o := allowOnly(t, srv, Options{AllowHost: func(host string) bool { return host == "127.0.0.1" }})
	_, err := New(o).Do(newPost(t, srv.URL))
	if !errors.Is(err, ErrBlockedDestination) {
		t.Fatalf("expected ErrBlockedDestination, got %v", err)
	}
}

func TestDoBlocksRedirectToInternal(t *testing.T) {
	internal := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		t.Error("internal server reached through a redirect")
	}))
	defer internal.Close()
	public := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, internal.URL, http.StatusTemporaryRedirect)
	}))
	defer public.Close()

	_, err := New(allowOnly(t, public, Options{})).Do(newPost(t, public.URL))
	if !errors.Is(err, ErrBlockedDestination) {
		t.Fatalf("expected ErrBlockedDestination, got %v", err)
	}
}

func TestDoOKReturnsStatusAndLimitsBody(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.Header.Get("User-Agent") == "" || r.Header.Get("X-Test") != "1" {
			t.Errorf("method %s, ua %q, header %q", r.Method, r.Header.Get("User-Agent"), r.Header.Get("X-Test"))
		}
		w.Header().Set("Transfer-Encoding", "chunked")
		w.WriteHeader(http.StatusGone)
		_, _ = w.Write([]byte(strings.Repeat("a", 2048)))
	}))
	defer srv.Close()

	req := newPost(t, srv.URL)
	req.Header.Set("X-Test", "1")
	resp, err := New(allowOnly(t, srv, Options{MaxBytes: 1024})).Do(req)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusGone {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	if _, err := io.ReadAll(resp.Body); !errors.Is(err, ErrResponseTooLarge) {
		t.Fatalf("expected ErrResponseTooLarge reading the body, got %v", err)
	}
}

func TestCheckHost(t *testing.T) {
	for _, h := range []string{"127.0.0.1", "10.0.0.1", "::1", "169.254.169.254", "localhost"} {
		if err := CheckHost(context.Background(), h); !errors.Is(err, ErrBlockedDestination) {
			t.Errorf("%s: expected ErrBlockedDestination, got %v", h, err)
		}
	}
	if err := CheckHost(context.Background(), "8.8.8.8"); err != nil {
		t.Errorf("public IP: %v", err)
	}
}
