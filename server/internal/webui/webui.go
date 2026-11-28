// Package webui embeds the compiled web app (copied from web/dist by
// `npm run build`, see scripts/copy-web.mjs).
package webui

import (
	"embed"
	"io/fs"
	"testing/fstest"
)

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
