package core

import (
	"errors"
	"net/netip"
	"path"
	"regexp"
	"strings"

	"github.com/pocketbase/pocketbase/apis"
	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tools/hook"
)

// funnelHeader is set to "?1" by Tailscale serve on requests that arrive
// through Funnel (the public URL) and stripped from incoming requests, so a
// client cannot forge or remove it.
const funnelHeader = "Tailscale-Funnel-Request"

var headerName = regexp.MustCompile(`^[A-Za-z0-9-]+$`)

// ApplyTrustedProxy sets, in memory, the header whose right-most IP is the
// real client address (HUB_TRUSTED_PROXY_HEADER; Tailscale serve uses
// X-Forwarded-For). Empty trusts no header: the client is the TCP peer.
// The right-most entry is the one the proxy adds, so a forged header only
// changes the entries on its left (ARCHITECTURE.md §10).
func ApplyTrustedProxy(app core.App, getenv func(string) string) error {
	h := strings.TrimSpace(getenv("HUB_TRUSTED_PROXY_HEADER"))
	tp := &app.Settings().TrustedProxy
	tp.UseLeftmostIP = false
	if h == "" {
		tp.Headers = nil
		return nil
	}
	if !headerName.MatchString(h) {
		return errors.New("HUB_TRUSTED_PROXY_HEADER debe ser un nombre de cabecera, p. ej. X-Forwarded-For")
	}
	tp.Headers = []string{h}
	return nil
}

// adminOnlyPrefixes are the superuser-only routes hidden from the public URL.
// /api/backups is listed because its downloads authenticate with a query
// token, not with the Authorization header. Routes scoped to the superusers
// collection are matched by isSuperusersCollection.
var adminOnlyPrefixes = []string{
	"/_/",
	"/api/settings",
	"/api/backups",
	"/api/logs",
	"/api/crons",
}

// guardPrivateAdmin hides the PocketBase dashboard and the superuser API from
// requests that come through Funnel. They stay reachable from the tailnet and
// from the VM itself (ARCHITECTURE.md §10).
func guardPrivateAdmin(e *core.RequestEvent) error {
	if !isPublicRequest(e) {
		return e.Next()
	}
	if hasAdminPrefix(e.App, e.Request.URL.Path) {
		return apis.NewNotFoundError("Página no encontrada.", nil)
	}
	if e.HasSuperuserAuth() {
		return apis.NewForbiddenError("La administración solo está disponible desde la red privada.", nil)
	}
	return e.Next()
}

// collectionScopedPrefixes are the routes whose next segment names a collection.
var collectionScopedPrefixes = []string{"/api/collections/", "/api/files/"}

func hasAdminPrefix(app core.App, rawPath string) bool {
	// URL.Path is already decoded; Clean folds "." and duplicate slashes.
	p := path.Clean("/" + rawPath)
	for _, prefix := range adminOnlyPrefixes {
		if strings.HasPrefix(p, prefix) || p+"/" == prefix {
			return true
		}
	}
	for _, prefix := range collectionScopedPrefixes {
		if rest, ok := strings.CutPrefix(p, prefix); ok {
			seg, _, _ := strings.Cut(rest, "/")
			return isSuperusersCollection(app, seg)
		}
	}
	return false
}

// isSuperusersCollection mirrors how PocketBase resolves a collection in a
// route: by id or by name, case-insensitively (FindCachedCollectionByNameOrId).
func isSuperusersCollection(app core.App, seg string) bool {
	if seg == "" {
		return false
	}
	if strings.EqualFold(seg, core.CollectionNameSuperusers) {
		return true
	}
	c, err := app.FindCachedCollectionByNameOrId(seg)
	if err == nil && c.Name == core.CollectionNameSuperusers {
		return true
	}
	su, err := app.FindCachedCollectionByNameOrId(core.CollectionNameSuperusers)
	return err == nil && strings.EqualFold(seg, su.Id)
}

// isPublicRequest: Funnel marks its requests; as a second barrier, behind
// the trusted proxy a forwarded client address outside private ranges is
// public too. A request without the forwarded header did not come through
// the proxy: the hub publishes no public port, so it comes from the VM.
func isPublicRequest(e *core.RequestEvent) bool {
	if e.Request.Header.Get(funnelHeader) != "" {
		return true
	}
	headers := e.App.Settings().TrustedProxy.Headers
	if len(headers) == 0 || len(e.Request.Header.Values(headers[0])) == 0 {
		return false
	}
	addr, err := netip.ParseAddr(e.RealIP())
	if err != nil {
		return true
	}
	return !isPrivateAddr(addr.Unmap())
}

var cgnat = netip.MustParsePrefix("100.64.0.0/10") // Tailscale IPv4

func isPrivateAddr(a netip.Addr) bool {
	// IsPrivate includes fc00::/7, where Tailscale IPv6 (fd7a:115c:a1e0::/48) lives.
	return a.IsLoopback() || a.IsPrivate() || a.IsLinkLocalUnicast() || cgnat.Contains(a)
}

func registerPrivateAdminGuard(app core.App) {
	app.OnServe().BindFunc(func(se *core.ServeEvent) error {
		// Right after the auth token is loaded (to see superuser sessions) and
		// before the rate limiter.
		se.Router.Bind(&hook.Handler[*core.RequestEvent]{
			Id:       "hubPrivateAdmin",
			Priority: apis.DefaultLoadAuthTokenMiddlewarePriority + 1,
			Func:     guardPrivateAdmin,
		})
		return se.Next()
	})
}
