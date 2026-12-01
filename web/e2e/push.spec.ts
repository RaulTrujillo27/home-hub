import { createECDH, randomBytes } from 'node:crypto'
import { expect, test, type APIRequestContext, type Page } from '@playwright/test'
import { ADMIN_EMAIL, WEB_URL } from './support/env'
import { apiLogin, asSession, stateOf, type Session } from './support/seed'

// E8 «Avisos» in Mi perfil (#140) against the real server (with throwaway VAPID
// keys, e2e/launch.mjs) + the production build with its service worker, at
// 375 px: activate with the notification permission granted by Playwright,
// switch a notice type off and check both survive a reload. The push service
// itself is out of reach in e2e: PushManager is replaced by a stand-in that
// returns a well-formed subscription (the server validates and stores it),
// and the permission is simulated too (headless Chromium reports
// notifications as denied even after grantPermissions).
test.describe.configure({ mode: 'serial' })

const run = Date.now().toString(36)
const email = `ana.avisos.${run}@example.test`
const MOBILE = { width: 375, height: 740 }

let api: APIRequestContext
let ana: Session
let household = ''

/** A subscription the server accepts: FCM endpoint, P-256 public key and a 16-byte secret. */
function fakeSubscription() {
  const ecdh = createECDH('prime256v1')
  ecdh.generateKeys()
  return {
    endpoint: `https://fcm.googleapis.com/fcm/send/e2e-${run}`,
    keys: { p256dh: ecdh.getPublicKey().toString('base64url'), auth: randomBytes(16).toString('base64url') },
  }
}

/**
 * Replaces PushManager and the notification permission in the page (it starts
 * as "not asked" and the prompt grants it); both persist in localStorage
 * across reloads. `asked` counts the prompts.
 */
async function stubPush(page: Page, sub: ReturnType<typeof fakeSubscription>) {
  await page.addInitScript((sub) => {
    const KEY = 'e2e.pushSubscription'
    const PERMISSION = 'e2e.notificationPermission'
    Object.defineProperty(Notification, 'permission', { configurable: true, get: () => localStorage.getItem(PERMISSION) ?? 'default' })
    Notification.requestPermission = async () => {
      localStorage.setItem(PERMISSION, 'granted')
      localStorage.setItem('e2e.asked', String(Number(localStorage.getItem('e2e.asked') ?? '0') + 1))
      return 'granted'
    }
    const make = (serverKey: number[]) => ({
      endpoint: sub.endpoint,
      options: { applicationServerKey: new Uint8Array(serverKey).buffer, userVisibleOnly: true },
      toJSON: () => sub,
      unsubscribe: async () => {
        localStorage.removeItem(KEY)
        return true
      },
    })
    const saved = () => {
      const raw = localStorage.getItem(KEY)
      return raw ? make(JSON.parse(raw) as number[]) : null
    }
    PushManager.prototype.getSubscription = async function () {
      return saved() as unknown as PushSubscription
    }
    PushManager.prototype.subscribe = async function (options?: PushSubscriptionOptionsInit) {
      const key = options?.applicationServerKey
      const bytes = key instanceof ArrayBuffer ? new Uint8Array(key) : ArrayBuffer.isView(key) ? new Uint8Array(key.buffer, key.byteOffset, key.byteLength) : new Uint8Array()
      localStorage.setItem(KEY, JSON.stringify([...bytes]))
      return saved() as unknown as PushSubscription
    }
  }, sub)
}

test.beforeAll(async ({ playwright }) => {
  // Waiting for the server's code limits may take a few minutes when other spec files ran first.
  test.setTimeout(420_000)
  api = await playwright.request.newContext({ baseURL: WEB_URL })
  const admin = asSession(api, await apiLogin(api, ADMIN_EMAIL))
  household = await admin.createHousehold(`Casa Avisos ${run}`)
  await admin.addMember(household, email, 'Ana')
  for (const id of ['calendar', 'chores', 'shopping']) await admin.enableModule(household, id)
  ana = await apiLogin(api, email)
})

test.afterAll(async () => {
  await api?.dispose()
})

test('a 375 px: activa los avisos con el permiso concedido, apaga un tipo y se mantiene al recargar', async ({ browser }) => {
  const context = await browser.newContext({ storageState: stateOf(ana), viewport: MOBILE })
  await context.grantPermissions(['notifications'], { origin: WEB_URL })
  const page = await context.newPage()
  const sub = fakeSubscription()
  await stubPush(page, sub)

  await page.goto(`/h/${household}/profile`)
  const section = page.getByRole('region', { name: 'Avisos' })
  await expect(section).toBeVisible()

  const activate = section.getByRole('button', { name: 'Activar en este dispositivo' })
  await expect(activate).toBeVisible()
  // The permission is only asked on the tap.
  expect(await page.evaluate(() => localStorage.getItem('e2e.asked'))).toBeNull()
  await activate.click()
  await expect(section.getByText('Activados en este dispositivo.')).toBeVisible()
  await expect(section.getByRole('button', { name: 'Enviar aviso de prueba' })).toBeVisible()
  expect(await page.evaluate(() => localStorage.getItem('e2e.asked'))).toBe('1')

  // The server keeps it as one of Ana's devices (owner-only list rule).
  const mine = await asSession(api, ana).get('/api/collections/push_subscriptions/records')
  expect(mine.ok()).toBe(true)
  expect(((await mine.json()) as { items: { endpoint: string }[] }).items.map((s) => s.endpoint)).toEqual([sub.endpoint])

  const chores = section.getByRole('switch', { name: 'Tareas de hoy' })
  const shopping = section.getByRole('switch', { name: 'Cambios en la lista de la compra' })
  await expect(chores).toBeChecked()
  await expect(shopping).not.toBeChecked()
  // Touch targets: the whole labelled row is at least 44 px tall.
  for (const row of await section.locator('label').filter({ has: page.getByRole('switch') }).all()) {
    expect((await row.boundingBox())!.height).toBeGreaterThanOrEqual(44)
  }
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(MOBILE.width)

  await chores.click()
  await expect(chores).not.toBeChecked()
  await expect(chores).toBeEnabled()

  await page.reload()
  await expect(section.getByText('Activados en este dispositivo.')).toBeVisible()
  await expect(section.getByRole('switch', { name: 'Tareas de hoy' })).not.toBeChecked()
  await expect(section.getByRole('switch', { name: 'Eventos nuevos' })).toBeChecked()
  await context.close()
})
