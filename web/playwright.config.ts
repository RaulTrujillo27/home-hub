import { defineConfig, devices } from '@playwright/test'
import { ADMIN_EMAIL, ASSISTANT_ADDR, HUB_ADDR, MAILPIT_ADDR, MAILPIT_URL, SMTP_ADDR, WEB_URL } from './e2e/support/env'

const [smtpHost, smtpPort] = SMTP_ADDR.split(':')

// e2e against a throwaway stack (docs/modules/core.md): Mailpit + the real Go
// server with a fresh data dir + the built web (vite preview) proxying /api to it. Each run starts
// from an empty database; the specs seed it through the app itself.
export default defineConfig({
  testDir: './e2e',
  fullyParallel: false,
  workers: 1,
  retries: 0, // a retry would spend more OTP emails and hit the per-IP rate limit
  timeout: 60_000,
  reporter: process.env.CI ? [['line'], ['html', { open: 'never' }]] : 'list',
  use: { baseURL: WEB_URL, trace: 'retain-on-failure' },
  projects: [{ name: 'chromium', use: { ...devices['Pixel 5'], browserName: 'chromium' } }],
  webServer: [
    {
      command: 'node e2e/launch.mjs mail',
      url: `${MAILPIT_URL}/api/v1/info`,
      env: { E2E_SMTP_ADDR: SMTP_ADDR, E2E_MAILPIT_ADDR: MAILPIT_ADDR },
      reuseExistingServer: false,
      timeout: 120_000,
    },
    {
      command: 'node e2e/launch.mjs hub',
      url: `http://${HUB_ADDR}/api/health`,
      // Explicit values override anything in the shell: never a real SMTP account.
      env: {
        E2E_HUB_ADDR: HUB_ADDR,
        E2E_ASSISTANT_ADDR: ASSISTANT_ADDR,
        HUB_PUBLIC_URL: WEB_URL,
        HUB_ADMIN_EMAIL: ADMIN_EMAIL,
        HUB_ADMIN_NAME: 'Admin e2e',
        SMTP_HOST: smtpHost,
        SMTP_PORT: smtpPort,
        SMTP_USER: '',
        SMTP_PASSWORD: '',
        SMTP_TLS: '',
        SMTP_SENDER: 'Hub Familiar <hub@example.test>',
      },
      reuseExistingServer: false,
      timeout: 240_000, // first run compiles the server
    },
    {
      // The production build (vite preview): the service worker only exists there.
      // Same /api and /_ proxy to the e2e server as in dev.
      command: 'npx vite build --logLevel warn && npx vite preview --port 5174 --strictPort',
      url: WEB_URL,
      env: { HUB_API_URL: `http://${HUB_ADDR}` },
      reuseExistingServer: false,
      timeout: 120_000,
    },
  ],
})
