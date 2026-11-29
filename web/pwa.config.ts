import type { VitePWAOptions } from 'vite-plugin-pwa'

/**
 * Paths answered by the Go server (API and the PocketBase dashboard). The
 * service worker never caches them nor answers them with the app shell, so no
 * household or user data can be served from a cache (see pwa-config.test.ts).
 */
export const SERVER_PATHS = [/^\/api(\/|$)/, /^\/_(\/|$)/]

const THEME = '#0f766e'

/** vite-plugin-pwa: installable "Hub Familiar" with an app-shell-only service worker. */
export const pwaOptions: Partial<VitePWAOptions> = {
  // A new version waits for the "Actualizar" button (UpdateNotice), never reloads mid-action.
  registerType: 'prompt',
  // Registered by UpdateNotice through virtual:pwa-register/react.
  injectRegister: false,
  manifest: {
    id: '/',
    name: 'Hub Familiar',
    short_name: 'Hub',
    description: 'La plataforma privada de tu casa.',
    lang: 'es',
    dir: 'ltr',
    theme_color: THEME,
    background_color: '#f8fafc',
    display: 'standalone',
    start_url: '/',
    scope: '/',
    icons: [
      { src: 'icon-192.png', sizes: '192x192', type: 'image/png', purpose: 'any' },
      { src: 'icon-512.png', sizes: '512x512', type: 'image/png', purpose: 'any' },
      { src: 'icon-maskable-512.png', sizes: '512x512', type: 'image/png', purpose: 'maskable' },
      { src: 'icon.svg', sizes: 'any', type: 'image/svg+xml', purpose: 'any' },
    ],
  },
  workbox: {
    // App shell only: the built HTML, JS, CSS, manifest and icons from public/.
    globPatterns: ['**/*.{html,js,css,svg,png,ico,webmanifest}'],
    navigateFallback: 'index.html',
    navigateFallbackDenylist: SERVER_PATHS,
    // No runtime caching at all: API responses always go to the network.
    runtimeCaching: [],
    cleanupOutdatedCaches: true,
  },
}
