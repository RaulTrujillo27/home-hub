// Package webui embeds the compiled web app (copied from web/dist by
// `npm run build`, see scripts/copy-web.mjs).
package webui

import (
	"embed"
	"io/fs"
	"path"
	"strings"
	"testing/fstest"

	"github.com/pocketbase/pocketbase/apis"
	"github.com/pocketbase/pocketbase/core"
)

// Cache-Control values. Vite writes content-hashed files to assets/, so they
// never change; everything else (index.html, sw.js, manifest.webmanifest, the
// SPA fallback, icons) must be revalidated so a new version is noticed soon.
const (
	cacheNoCache   = "no-cache"
	cacheImmutable = "public, max-age=31536000, immutable"
)

// Handler serves fsys as the SPA (falling back to index.html for client
// routes) with the Cache-Control above. Bind it to GET /{path...}.
func Handler(fsys fs.FS) func(*core.RequestEvent) error {
	static := apis.Static(fsys, true)
	return func(e *core.RequestEvent) error {
		e.Response.Header().Set("Cache-Control", cacheControl(fsys, e.Request.PathValue(apis.StaticWildcardParam)))
		return static(e)
	}
}

// cacheControl is long-lived only for an existing file under assets/: a
// missing one is answered with index.html, which must not be cached.
func cacheControl(fsys fs.FS, name string) string {
	name = path.Clean(strings.TrimPrefix(name, "/"))
	if !strings.HasPrefix(name, "assets/") {
		return cacheNoCache
	}
	if fi, err := fs.Stat(fsys, name); err != nil || fi.IsDir() {
		return cacheNoCache
	}
	return cacheImmutable
}

//go:embed all:dist
var embedded embed.FS

const placeholder = `<!doctype html><html lang="es"><meta charset="utf-8">
<meta name="viewport" content="width=device-width,initial-scale=1">
<title>Hub Familiar</title>
<body style="font-family:system-ui;padding:16px">
<h1>Hub Familiar</h1>
<p>La web no está compilada en este binario. Ejecuta <code>npm run build</code>
o usa <code>npm run dev</code> y abre http://localhost:5173.</p>
</body></html>`

// FS returns the embedded web app, or a placeholder page when the web
// has not been built into this binary.
func FS() fs.FS {
	dist, err := fs.Sub(embedded, "dist")
	if err != nil {
		panic(err) // the dist directory is always embedded (.gitkeep)
	}
	if _, err := fs.Stat(dist, "index.html"); err != nil {
		return fstest.MapFS{"index.html": {Data: []byte(placeholder)}}
	}
	return dist
}
