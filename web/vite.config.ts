import { fileURLToPath } from 'node:url'
import { defineConfig } from 'vitest/config'
import react from '@vitejs/plugin-react'
import tailwindcss from '@tailwindcss/vite'
import { VitePWA } from 'vite-plugin-pwa'
import { pwaOptions } from './pwa.config.ts'

// Go server behind the dev/preview proxy; the e2e stack points it to its own port.
const apiTarget = process.env.HUB_API_URL || 'http://127.0.0.1:8090'
// The Go server answers the API and the PocketBase dashboard (the paths the service worker never caches).
const proxy = { '/api': apiTarget, '/_': apiTarget }

export default defineConfig({
  plugins: [react(), tailwindcss(), VitePWA(pwaOptions)],
  server: { port: 5173, proxy },
  // `vite preview` serves the production build (with its service worker) for the e2e.
  preview: { proxy },
  build: { outDir: 'dist' },
  test: {
    environment: 'jsdom',
    globals: true,
    setupFiles: ['./src/test-setup.ts'],
    include: ['src/**/*.test.{ts,tsx}'],
    // The plugin only provides its virtual modules to Vite dev/build: a no-op stand-in for tests.
    alias: { 'virtual:pwa-register/react': fileURLToPath(new URL('./src/test/pwa-register.ts', import.meta.url)) },
  },
})
