// Package safehttp provides the only HTTP client allowed to fetch
// user-supplied external URLs (CLAUDE.md rule 7).
//
// Protections:
//   - only http and https schemes, also on every redirect;
//   - the destination IP is checked at dial time, after DNS resolution, so
//     DNS rebinding and redirects to internal hosts are blocked too;
//   - private, loopback, link-local, CGNAT (Tailscale), multicast and
//     unspecified ranges are rejected, including IPv4-mapped IPv6;
//   - environment proxies are ignored (a proxy would bypass the dial check);
//   - overall timeout, redirect limit and response size limit;
//   - optionally, https only and a host allowlist (Options.HTTPSOnly,
//     Options.AllowHost), also checked on every redirect.
package safehttp

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"syscall"
	"time"
)

var (
	// ErrBlockedDestination is returned when the target resolves to a forbidden IP.
	ErrBlockedDestination = errors.New("safehttp: destination not allowed")
	// ErrBlockedScheme is returned for any scheme other than http or https.
	ErrBlockedScheme = errors.New("safehttp: scheme not allowed")
	// ErrTooManyRedirects is returned when the redirect limit is exceeded.
	ErrTooManyRedirects = errors.New("safehttp: too many redirects")
	// ErrResponseTooLarge is returned when the body exceeds MaxBytes.
	ErrResponseTooLarge = errors.New("safehttp: response too large")
)

// Options configures a Client. Zero values use the defaults.
type Options struct {
	Timeout      time.Duration // default 10s
	MaxRedirects int           // default 5
	MaxBytes     int64         // default 5 MiB
	UserAgent    string        // default "HubFamiliar/1.0"
	// HTTPSOnly rejects plain http, also on redirects.
	HTTPSOnly bool
	// AllowHost, when set, must accept the (lower-case) host of the request
	// and of every redirect; otherwise the request fails with
	// ErrBlockedDestination. The IP checks still apply to allowed hosts.
	AllowHost func(host string) bool

	// allowAddr lets tests whitelist specific loopback test servers.
	allowAddr func(netip.AddrPort) bool
}

// Client fetches external URLs safely.
type Client struct {
	http      *http.Client
	maxBytes  int64
	ua        string
	httpsOnly bool
	allowHost func(string) bool
}

// New returns a Client with the given options.
func New(opts Options) *Client {
	if opts.Timeout <= 0 {
		opts.Timeout = 10 * time.Second
	}
	if opts.MaxRedirects <= 0 {
		opts.MaxRedirects = 5
	}
	if opts.MaxBytes <= 0 {
		opts.MaxBytes = 5 << 20
	}
	if opts.UserAgent == "" {
		opts.UserAgent = "HubFamiliar/1.0"
	}

	dialer := &net.Dialer{
		Timeout: 5 * time.Second,
		Control: func(_, address string, _ syscall.RawConn) error {
			ap, err := netip.ParseAddrPort(address)
			if err != nil {
				return fmt.Errorf("%w: %v", ErrBlockedDestination, err)
			}
			if opts.allowAddr != nil && opts.allowAddr(ap) {
				return nil
			}
			if isBlockedIP(ap.Addr()) {
				return ErrBlockedDestination
			}
			return nil
		},
	}

	transport := &http.Transport{
		Proxy:                 nil,
		DialContext:           dialer.DialContext,
		ForceAttemptHTTP2:     true,
		TLSHandshakeTimeout:   5 * time.Second,
		ResponseHeaderTimeout: opts.Timeout,
		MaxIdleConns:          10,
		IdleConnTimeout:       30 * time.Second,
	}

	maxRedirects := opts.MaxRedirects
	c := &Client{
		maxBytes:  opts.MaxBytes,
		ua:        opts.UserAgent,
		httpsOnly: opts.HTTPSOnly,
		allowHost: opts.AllowHost,
	}
	c.http = &http.Client{
		Timeout:   opts.Timeout,
		Transport: transport,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= maxRedirects {
				return ErrTooManyRedirects
			}
			return c.checkURL(req.URL)
		},
	}
	return c
}

// checkURL applies the scheme and host checks of this client.
func (c *Client) checkURL(u *url.URL) error {
	if err := checkScheme(u); err != nil {
		return err
	}
	if c.httpsOnly && u.Scheme != "https" {
		return ErrBlockedScheme
	}
	if c.allowHost != nil && !c.allowHost(strings.ToLower(u.Hostname())) {
		return fmt.Errorf("%w: host not in the allowlist", ErrBlockedDestination)
	}
	return nil
}

// Do sends req (any method, with its headers and body) with the same
// protections as Get, plus HTTPSOnly and AllowHost. Unlike Get, any status is
// returned as a response: the caller checks it and closes the body. Reading
// more than MaxBytes of the body fails with ErrResponseTooLarge.
func (c *Client) Do(req *http.Request) (*http.Response, error) {
	if req == nil || req.URL == nil {
		return nil, fmt.Errorf("safehttp: nil request")
	}
	if err := c.checkURL(req.URL); err != nil {
		return nil, err
	}
	if req.Header.Get("User-Agent") == "" {
		req.Header.Set("User-Agent", c.ua)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.ContentLength > c.maxBytes {
		resp.Body.Close()
		return nil, ErrResponseTooLarge
	}
	resp.Body = &limitedBody{rc: resp.Body, left: c.maxBytes}
	return resp, nil
}

// limitedBody fails with ErrResponseTooLarge once more than left bytes are read.
type limitedBody struct {
	rc   io.ReadCloser
	left int64
}

func (b *limitedBody) Read(p []byte) (int, error) {
	if b.left < 0 {
		return 0, ErrResponseTooLarge
	}
	if int64(len(p)) > b.left+1 {
		p = p[:b.left+1]
	}
	n, err := b.rc.Read(p)
	b.left -= int64(n)
	if b.left < 0 {
		return n - int(-b.left), ErrResponseTooLarge
	}
	return n, err
}

func (b *limitedBody) Close() error { return b.rc.Close() }

// CheckHost resolves host (a name or an IP literal) and fails with
// ErrBlockedDestination if any of its addresses is in a blocked range. Use it
// to reject a URL up front (e.g. when it is saved); Get and Do still check
// the IP at dial time.
func CheckHost(ctx context.Context, host string) error {
	addrs, err := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
	if err != nil {
		return fmt.Errorf("safehttp: resolve host: %w", err)
	}
	if len(addrs) == 0 {
		return fmt.Errorf("%w: host has no addresses", ErrBlockedDestination)
	}
	for _, a := range addrs {
		if isBlockedIP(a) {
			return ErrBlockedDestination
		}
	}
	return nil
}

// Get fetches rawURL and returns at most MaxBytes of its body.
// Non-2xx responses are returned as errors.
func (c *Client) Get(ctx context.Context, rawURL string) ([]byte, error) {
	u, err := url.Parse(rawURL)
	if err != nil {
		return nil, fmt.Errorf("safehttp: invalid url: %w", err)
	}
	if err := c.checkURL(u); err != nil {
		return nil, err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, fmt.Errorf("safehttp: build request: %w", err)
	}
	req.Header.Set("User-Agent", c.ua)

	resp, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return nil, fmt.Errorf("safehttp: unexpected status %d", resp.StatusCode)
	}
	if resp.ContentLength > c.maxBytes {
		return nil, ErrResponseTooLarge
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, c.maxBytes+1))
	if err != nil {
		return nil, fmt.Errorf("safehttp: read body: %w", err)
	}
	if int64(len(body)) > c.maxBytes {
		return nil, ErrResponseTooLarge
	}
	return body, nil
}

func checkScheme(u *url.URL) error {
	if u.Scheme != "http" && u.Scheme != "https" {
		return ErrBlockedScheme
	}
	if u.Hostname() == "" {
		return fmt.Errorf("%w: empty host", ErrBlockedDestination)
	}
	return nil
}

var blockedPrefixes = mustPrefixes(
	"0.0.0.0/8",       // "this" network
	"100.64.0.0/10",   // CGNAT (also Tailscale)
	"192.0.0.0/24",    // IETF protocol assignments
	"192.0.2.0/24",    // TEST-NET-1
	"198.18.0.0/15",   // benchmarking
	"198.51.100.0/24", // TEST-NET-2
	"203.0.113.0/24",  // TEST-NET-3
	"240.0.0.0/4",     // reserved
	"64:ff9b::/96",    // NAT64 (can map to internal IPv4)
	"2001:db8::/32",   // documentation
)

func isBlockedIP(a netip.Addr) bool {
	a = a.Unmap()
	if !a.IsValid() ||
		a.IsLoopback() ||
		a.IsPrivate() || // 10/8, 172.16/12, 192.168/16, fc00::/7
		a.IsLinkLocalUnicast() || // 169.254/16 (cloud metadata), fe80::/10
		a.IsLinkLocalMulticast() ||
		a.IsInterfaceLocalMulticast() ||
		a.IsMulticast() ||
		a.IsUnspecified() {
		return true
	}
	if a == netip.AddrFrom4([4]byte{255, 255, 255, 255}) {
		return true
	}
	for _, p := range blockedPrefixes {
		if p.Contains(a) {
			return true
		}
	}
	return false
}

func mustPrefixes(cidrs ...string) []netip.Prefix {
	out := make([]netip.Prefix, len(cidrs))
	for i, c := range cidrs {
		out[i] = netip.MustParsePrefix(c)
	}
	return out
}
