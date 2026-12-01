import type { VitePWAOptions } from 'vite-plugin-pwa'

const THEME = '#0f766e'

/**
 * vite-plugin-pwa: installable "Hub Familiar". Our own service worker
 * (src/sw.ts, injectManifest): app shell only plus the push handlers.
 */
export const pwaOptions: Partial<VitePWAOptions> = {
  strategies: 'injectManifest',
  srcDir: 'src',
  filename: 'sw.ts',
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
  injectManifest: {
    // App shell only: the built HTML, JS, CSS, manifest and icons from public/.
    // Navigations fall back to index.html except the server paths
    // (src/sw/server-paths.ts) and there is no runtime caching: both live in
    // src/sw.ts and are checked by pwa-config.test.ts.
    globPatterns: ['**/*.{html,js,css,svg,png,ico,webmanifest}'],
  },
}
