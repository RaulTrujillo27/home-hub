package notify

import (
	"context"
	"crypto/ecdh"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	webpush "github.com/SherClockHolmes/webpush-go"

	"github.com/raultrujillo27/home-hub/server/internal/platform/safehttp"
)

// Subscription is a device's push subscription (PushSubscription.toJSON()).
type Subscription struct {
	Endpoint string
	P256dh   string
	Auth     string
}

// SendOptions are the Web Push headers of a send.
type SendOptions struct {
	TTL     time.Duration // how long the push service keeps it while the device is offline
	Urgency Urgency
	Topic   string
}

// Sender delivers an encrypted payload to one subscription. A non-2xx answer
// of the push service is returned as *StatusError.
type Sender interface {
	Send(ctx context.Context, sub Subscription, payload []byte, opts SendOptions) error
}

// StatusError is a non-2xx answer of the push service.
type StatusError struct {
	Code int
}

func (e *StatusError) Error() string {
	return fmt.Sprintf("push: el servicio de avisos respondió %d", e.Code)
}

// HTTPClient sends the push request (safehttp.Client in production).
type HTTPClient interface {
	Do(*http.Request) (*http.Response, error)
}

// pushHostSuffixes are the push services browsers use (D4): Mozilla, Apple
// and Microsoft hand out subdomains; Google uses fcm.googleapis.com.
var pushHostSuffixes = []string{".push.services.mozilla.com", ".push.apple.com", ".notify.windows.com"}

var hostRe = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]*[a-z0-9])?(\.[a-z0-9]([a-z0-9-]*[a-z0-9])?)+$`)

// PushHostAllowed reports whether host (lower-case) is a known push service.
func PushHostAllowed(host string) bool {
	if !hostRe.MatchString(host) {
		return false
	}
	if host == "fcm.googleapis.com" {
		return true
	}
	for _, s := range pushHostSuffixes {
		if strings.HasSuffix(host, s) && len(host) > len(s) {
			return true
		}
	}
	return false
}

var errBadEndpoint = errors.New("push: endpoint not allowed")

// checkEndpoint validates an endpoint without network access: https, no
// credentials, default port, at most maxEndpoint bytes and an allowed host.
// It returns the host.
func checkEndpoint(raw string, allowHost func(string) bool) (string, error) {
	if raw == "" || len(raw) > maxEndpoint {
		return "", errBadEndpoint
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Opaque != "" || (u.Port() != "" && u.Port() != "443") {
		return "", errBadEndpoint
	}
	host := strings.ToLower(u.Hostname())
	if !allowHost(host) {
		return "", errBadEndpoint
	}
	return host, nil
}

// defaultCheckHost: every address the host resolves to must be public.
func defaultCheckHost(ctx context.Context, host string) error {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	return safehttp.CheckHost(ctx, host)
}

// validKeys checks the subscription keys: p256dh is an uncompressed P-256
// point and auth a 16-byte secret, both base64url.
func validKeys(p256dh, auth string) bool {
	p, err := decodeB64URL(p256dh)
	if err != nil {
		return false
	}
	if _, err := ecdh.P256().NewPublicKey(p); err != nil {
		return false
	}
	a, err := decodeB64URL(auth)
	return err == nil && len(a) == 16
}

// webPushSender implements Sender with RFC 8291 encryption and RFC 8292
// VAPID (github.com/SherClockHolmes/webpush-go).
type webPushSender struct {
	vapid      *VAPID
	subscriber string
	client     HTTPClient
}

// NewWebPushSender returns the Web Push Sender. A nil client uses safehttp
// restricted to the push services allowlist (https only, no internal IPs,
// also after redirects).
func NewWebPushSender(v *VAPID, client HTTPClient) Sender {
	if client == nil {
		return newSafeWebPushSender(v, PushHostAllowed)
	}
	return newWebPushSender(v, client)
}

func newSafeWebPushSender(v *VAPID, allowHost func(string) bool) Sender {
	return newWebPushSender(v, safehttp.New(safehttp.Options{
		Timeout: sendTimeout, MaxRedirects: 2, MaxBytes: 64 << 10, HTTPSOnly: true, AllowHost: allowHost,
	}))
}

func newWebPushSender(v *VAPID, client HTTPClient) *webPushSender {
	// webpush-go prefixes "mailto:" to any subscriber that is not https.
	return &webPushSender{vapid: v, subscriber: strings.TrimPrefix(v.Subject, "mailto:"), client: client}
}

func (s *webPushSender) Send(ctx context.Context, sub Subscription, payload []byte, opts SendOptions) error {
	resp, err := webpush.SendNotificationWithContext(ctx, payload,
		&webpush.Subscription{Endpoint: sub.Endpoint, Keys: webpush.Keys{P256dh: sub.P256dh, Auth: sub.Auth}},
		&webpush.Options{
			HTTPClient:      s.client,
			Subscriber:      s.subscriber,
			VAPIDPublicKey:  s.vapid.PublicKey,
			VAPIDPrivateKey: s.vapid.private,
			TTL:             max(int(opts.TTL/time.Second), 0),
			Urgency:         webpush.Urgency(opts.Urgency),
			Topic:           opts.Topic,
		})
	if err != nil {
		return withoutURL(err)
	}
	if err := resp.Body.Close(); err != nil {
		return withoutURL(err)
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return &StatusError{Code: resp.StatusCode}
	}
	return nil
}

// withoutURL drops the request URL (the endpoint) that net/http adds to its
// errors, so it never reaches the logs.
func withoutURL(err error) error {
	var ue *url.Error
	if errors.As(err, &ue) {
		return fmt.Errorf("push: %s: %w", ue.Op, ue.Err)
	}
	return err
}
