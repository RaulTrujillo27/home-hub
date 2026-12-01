package notify

import (
	"context"
	"log/slog"

	"github.com/pocketbase/pocketbase/core"
)

// SetHostCheck replaces the DNS check of Subscribe (tests never resolve).
func SetHostCheck(app core.App, check func(ctx context.Context, host string) error) {
	r := rt(app)
	r.mu.Lock()
	defer r.mu.Unlock()
	r.checkHost = check
}

// PrivateKeyOf exposes the private key to assert it never leaks.
func PrivateKeyOf(v *VAPID) string { return v.private }

// NewSafeWebPushSender is the production sender with another host allowlist.
func NewSafeWebPushSender(v *VAPID, allowHost func(string) bool) Sender {
	return newSafeWebPushSender(v, allowHost)
}

// ApplyVAPID is applyVAPID with a test logger.
func ApplyVAPID(app core.App, getenv func(string) string, logger *slog.Logger) error {
	return applyVAPID(app, getenv, logger)
}
