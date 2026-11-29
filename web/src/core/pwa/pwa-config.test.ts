// @vitest-environment node
import { existsSync, readFileSync } from 'node:fs'
import { join } from 'node:path'
import { pwaOptions } from '../../../pwa.config'

const webDir = join(__dirname, '..', '..', '..')
const workbox = pwaOptions.workbox!
const manifest = pwaOptions.manifest || {}

describe('service worker: nunca guarda datos del servidor', () => {
  it('no hay caché en tiempo de ejecución (ninguna respuesta de /api ni /_ se guarda)', () => {
    expect(workbox.runtimeCaching ?? []).toEqual([])
  })

  it('el precache solo incluye ficheros estáticos del shell', () => {
    for (const pattern of workbox.globPatterns ?? []) {
      expect(pattern).toMatch(/^\*\*\/\*\.\{[a-z,]+\}$/)
      expect(pattern).not.toMatch(/api|json/)
    }
    expect(workbox.additionalManifestEntries ?? []).toEqual([])
  })

  it('las navegaciones caen en index.html salvo /api y /_', () => {
    expect(workbox.navigateFallback).toBe('index.html')
    const denied = (path: string) => (workbox.navigateFallbackDenylist ?? []).some((re) => re.test(path))
    for (const path of ['/api/hub/households/x/modules', '/api/collections/users/records', '/api', '/_/', '/_/#/collections']) {
      expect(denied(path), path).toBe(true)
    }
    for (const path of ['/', '/login', '/h/abc', '/h/abc/board', '/admin']) {
      expect(denied(path), path).toBe(false)
    }
  })

  it('una versión nueva espera al aviso «Actualizar» (sin recarga silenciosa)', () => {
    expect(pwaOptions.registerType).toBe('prompt')
    expect(workbox.skipWaiting).not.toBe(true)
    expect(workbox.cleanupOutdatedCaches).toBe(true)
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
    expect(workbox.globPatterns?.some((p) => p.includes('png'))).toBe(true)
  })
})
