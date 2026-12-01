// @vitest-environment node
import { existsSync, readFileSync } from 'node:fs'
import { join } from 'node:path'
import { pwaOptions } from '../../../pwa.config'
import { isSkipWaiting, setupShell } from '../../sw/handlers'
import { SERVER_PATHS } from '../../sw/server-paths'

const webDir = join(__dirname, '..', '..', '..')
const inject = pwaOptions.injectManifest!
const manifest = pwaOptions.manifest || {}
const swSource = readFileSync(join(webDir, 'src', 'sw.ts'), 'utf8')

/** Runs the service worker's shell wiring with fake workbox pieces. */
function wireShell() {
  const deps = {
    precacheAndRoute: vi.fn(),
    cleanupOutdatedCaches: vi.fn(),
    createHandlerBoundToURL: vi.fn((url: string) => ({ url })),
    navigationRoute: vi.fn((handler: { url: string }, options: { denylist: RegExp[] }) => ({ handler, options })),
    registerRoute: vi.fn(),
  }
  setupShell(deps, ['index.html'], SERVER_PATHS)
  return deps
}

describe('service worker: nunca guarda datos del servidor', () => {
  it('es nuestro src/sw.ts (injectManifest) y solo registra la ruta de navegación del shell', () => {
    expect(pwaOptions).toMatchObject({ strategies: 'injectManifest', srcDir: 'src', filename: 'sw.ts' })
    const deps = wireShell()
    expect(deps.precacheAndRoute).toHaveBeenCalledWith(['index.html'])
    expect(deps.cleanupOutdatedCaches).toHaveBeenCalled()
    // A single route: navigations. No runtime caching (nothing from /api or /_ is stored).
    expect(deps.registerRoute).toHaveBeenCalledTimes(1)
    expect(deps.createHandlerBoundToURL).toHaveBeenCalledWith('index.html')
  })

  it('src/sw.ts no añade caché en tiempo de ejecución ni responde a fetch por su cuenta', () => {
    expect(swSource).toContain('setupShell(')
    expect(swSource).not.toMatch(/workbox-(strategies|expiration|cacheable-response|recipes)/)
    expect(swSource).not.toMatch(/addEventListener\(\s*['"]fetch/)
    expect(swSource).not.toMatch(/caches\.open|clientsClaim/)
    expect(swSource.match(/registerRoute/g)).toHaveLength(2) // the import and the injected dependency
  })

  it('el precache solo incluye ficheros estáticos del shell', () => {
    expect(inject.globPatterns?.length).toBeGreaterThan(0)
    for (const pattern of inject.globPatterns ?? []) {
      expect(pattern).toMatch(/^\*\*\/\*\.\{[a-z,]+\}$/)
      expect(pattern).not.toMatch(/api|json/)
    }
    expect(inject.additionalManifestEntries ?? []).toEqual([])
  })

  it('las navegaciones caen en index.html salvo /api y /_', () => {
    const route = wireShell().navigationRoute.mock.calls[0]!
    expect(route[0]).toEqual({ url: 'index.html' })
    const denied = (path: string) => route[1].denylist.some((re) => re.test(path))
    for (const path of ['/api/hub/households/x/modules', '/api/collections/users/records', '/api', '/api/hub/push/config', '/_/', '/_/#/collections']) {
      expect(denied(path), path).toBe(true)
    }
    for (const path of ['/', '/login', '/h/abc', '/h/abc/board', '/admin', '/apiary']) {
      expect(denied(path), path).toBe(false)
    }
  })

  it('una versión nueva espera al aviso «Actualizar» (sin recarga silenciosa)', () => {
    expect(pwaOptions.registerType).toBe('prompt')
    // skipWaiting only on the SKIP_WAITING message that the "Actualizar" button sends.
    expect(swSource.match(/skipWaiting\(\)/g)).toHaveLength(1)
    expect(swSource).toMatch(/if \(isSkipWaiting\(event\.data\)\) void self\.skipWaiting\(\)/)
    expect(isSkipWaiting({ type: 'SKIP_WAITING' })).toBe(true)
    for (const other of [undefined, null, 'SKIP_WAITING', { type: 'OTHER' }]) expect(isSkipWaiting(other)).toBe(false)
  })
})

describe('requisitos de instalación', () => {
  it('manifest «Hub Familiar» standalone con iconos 192, 512 y maskable', () => {
    expect(manifest).toMatchObject({ name: 'Hub Familiar', display: 'standalone', start_url: '/', scope: '/', lang: 'es' })
    const icons = manifest.icons ?? []
    expect(icons.some((i) => i.sizes === '192x192' && i.type === 'image/png')).toBe(true)
    expect(icons.some((i) => i.sizes === '512x512' && i.type === 'image/png')).toBe(true)
    expect(icons.some((i) => i.purpose === 'maskable' && i.sizes === '512x512')).toBe(true)
    for (const icon of icons) expect(existsSync(join(webDir, 'public', icon.src)), icon.src).toBe(true)
  })

  it('index.html declara theme-color, apple-touch-icon, metadatos de iOS y safe areas', () => {
    const html = readFileSync(join(webDir, 'index.html'), 'utf8')
    expect(html).toContain(`<meta name="theme-color" content="${manifest.theme_color}" />`)
    expect(html).toMatch(/<meta name="viewport" content="[^"]*viewport-fit=cover/)
    expect(html).toContain('<link rel="apple-touch-icon" href="/apple-touch-icon.png" />')
    expect(html).toContain('<meta name="apple-mobile-web-app-capable" content="yes" />')
    expect(html).toContain('<meta name="mobile-web-app-capable" content="yes" />')
    expect(html).toContain('<meta name="apple-mobile-web-app-title" content="Hub Familiar" />')
    expect(html).toContain('<meta name="apple-mobile-web-app-status-bar-style" content="default" />')
    expect(existsSync(join(webDir, 'public', 'apple-touch-icon.png'))).toBe(true)
    expect(inject.globPatterns?.some((p) => p.includes('png'))).toBe(true)
  })
})
