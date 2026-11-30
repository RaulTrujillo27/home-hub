import { expect, test, type APIRequestContext, type Browser, type Page } from '@playwright/test'
import { CODE_SUBJECT } from './support/auth'
import { ADMIN_EMAIL, WEB_URL } from './support/env'
import { nextMessage, otpFrom, seenIds } from './support/mailpit'
import { apiLogin, asSession, stateOf, type Session, type State } from './support/seed'

// E4 Lista de la compra (#78) against the real server + the production build
// (service worker), at 375 px: offline outbox, live updates between two
// members, conflicts, and what stays on the device after logging out.
// Serial and sharing sessions: the server limits login codes per IP.
test.describe.configure({ mode: 'serial' })

const run = Date.now().toString(36)
const carlaEmail = `carla.${run}@example.test`
const daniEmail = `dani.${run}@example.test`
const evaEmail = `eva.${run}@example.test`
const MOBILE = { width: 375, height: 740 }
/** "In a few seconds" for live updates and syncing after the network comes back. */
const SOON = { timeout: 10_000 }

let api: APIRequestContext
let carla: Session
let dani: Session
let idA = ''
let idB = ''

type ServerItem = { id: string; name: string; quantity: number; unit: string; note: string; checked: boolean; checked_by: string }

/** Products of a household as the server has them, read with `session`. */
async function serverItems(session: Session, household: string): Promise<ServerItem[]> {
  const res = await asSession(api, session).get('/api/collections/shopping_items/records', {
    filter: `household="${household}"`,
    perPage: '500',
    sort: 'name',
  })
  expect(res.ok()).toBe(true)
  return ((await res.json()) as { items: ServerItem[] }).items
}

async function open(browser: Browser, state: State): Promise<Page> {
  const context = await browser.newContext({ storageState: state, viewport: MOBILE })
  return context.newPage()
}

const listPath = (household: string) => `/h/${household}/shopping`
const checkbox = (page: Page, name: string) => page.getByRole('checkbox', { name: `Marcar ${name}`, exact: true })
const row = (page: Page, name: string) => page.getByRole('listitem').filter({ has: checkbox(page, name) })
const allSaved = (page: Page) => expect(page.getByText('Todo guardado')).toBeVisible(SOON)

async function openList(page: Page, household = idA) {
  await page.goto(listPath(household))
  await expect(page.getByRole('heading', { name: 'Lista de la compra', level: 1 })).toBeVisible()
  await allSaved(page)
}

async function add(page: Page, name: string) {
  await page.getByLabel('Añadir producto').fill(name)
  await page.getByRole('button', { name: 'Añadir', exact: true }).click()
  await expect(checkbox(page, name)).toBeVisible()
}

async function edit(page: Page, name: string, fields: { quantity?: string; unit?: string; note?: string }) {
  await page.getByRole('button', { name: `Editar ${name}`, exact: true }).click()
  const sheet = page.getByRole('dialog', { name: 'Editar producto' })
  if (fields.quantity !== undefined) await sheet.getByLabel('Cantidad').fill(fields.quantity)
  if (fields.unit !== undefined) await sheet.getByLabel('Unidad').fill(fields.unit)
  if (fields.note !== undefined) await sheet.getByLabel('Nota').fill(fields.note)
  await sheet.getByRole('button', { name: 'Guardar' }).click()
  await expect(sheet).toHaveCount(0)
}

/** The checkbox follows the local copy: it changes once the change is saved on the device. */
async function mark(page: Page, name: string) {
  await checkbox(page, name).click()
  await expect(checkbox(page, name)).toBeChecked()
}

async function remove(page: Page, name: string) {
  await page.getByRole('button', { name: `Editar ${name}`, exact: true }).click()
  await page.getByRole('button', { name: 'Borrar producto' }).click()
  await page.getByRole('dialog', { name: `¿Borrar «${name}»?` }).getByRole('button', { name: 'Sí, borrar' }).click()
  await expect(checkbox(page, name)).toHaveCount(0)
}

/** Names of the local shopping databases on this device. */
const shoppingDatabases = (page: Page) =>
  page.evaluate(async () => (await indexedDB.databases()).map((d) => d.name ?? '').filter((n) => n.startsWith('hub-shopping-')))

/** The session the page holds (kept in memory, never printed). */
const sessionIn = (page: Page) => page.evaluate(() => JSON.parse(localStorage.getItem('pocketbase_auth') ?? '{}') as Session)

async function logout(page: Page) {
  await page.getByRole('button', { name: 'Menú de perfil' }).click()
  await page.getByRole('menuitem', { name: 'Cerrar sesión' }).click()
}

/**
 * Login by code through the UI. The server's per-IP code limits are shared
 * with the rest of the run: on a 429 the step is repeated once the window resets.
 */
async function loginInPage(page: Page, email: string) {
  const seen = await seenIds(page.request, email)
  await page.goto('/login')
  await page.getByLabel('Tu email').fill(email)
  const codeField = page.getByLabel('Código de 6 dígitos')
  await expect(async () => {
    if (!(await codeField.isVisible())) await page.getByRole('button', { name: 'Enviarme un código' }).click()
    await expect(codeField).toBeVisible({ timeout: 5_000 })
  }).toPass({ timeout: 200_000, intervals: [5_000] })
  await codeField.fill(otpFrom(await nextMessage(page.request, email, CODE_SUBJECT, seen)))
  const enter = page.getByRole('button', { name: 'Entrar', exact: true })
  await expect(async () => {
    if (/\/login/.test(page.url()) && (await enter.isEnabled())) await enter.click()
    await expect(page).not.toHaveURL(/\/login/, { timeout: 5_000 })
  }).toPass({ timeout: 200_000, intervals: [5_000] })
}

test.beforeAll(async ({ playwright }) => {
  // Waiting for the server's code limits may take up to a few minutes when other spec files ran first.
  test.setTimeout(420_000)
  api = await playwright.request.newContext({ baseURL: WEB_URL })
  const admin = asSession(api, await apiLogin(api, ADMIN_EMAIL))
  idA = await admin.createHousehold(`Casa Compra ${run}`)
  await admin.addMember(idA, carlaEmail, 'Carla')
  await admin.addMember(idA, daniEmail, 'Dani')
  await admin.enableModule(idA, 'shopping')
  // Someone of another household, with its own shopping list.
  idB = await admin.createHousehold(`Casa Otra ${run}`)
  await admin.addMember(idB, evaEmail, 'Eva')
  await admin.enableModule(idB, 'shopping')
  carla = await apiLogin(api, carlaEmail)
  dani = await apiLogin(api, daniEmail)
})

test.afterAll(async () => {
  await api?.dispose()
})

test('sin conexión: añadir, editar, marcar y borrar quedan pendientes y se envían al volver la red, sin duplicados', async ({ browser }) => {
  const page = await open(browser, stateOf(carla))
  const context = page.context()
  await openList(page)
  await expect(page.getByRole('heading', { name: 'Súper' })).toBeVisible()
  await expect(page.getByText('La lista está vacía')).toBeVisible()
  for (const name of ['Pan', 'Huevos', 'Tomates']) await add(page, name)
  await allSaved(page)
  expect((await serverItems(carla, idA)).map((i) => i.name)).toEqual(['Huevos', 'Pan', 'Tomates'])

  await context.setOffline(true)
  await expect(page.getByText('Sin conexión:')).toBeVisible()
  await add(page, 'Leche')
  await expect(row(page, 'Leche').getByText('Sin enviar')).toBeVisible()
  await edit(page, 'Leche', { note: 'sin lactosa' })
  await edit(page, 'Pan', { quantity: '2', note: 'integral' })
  await mark(page, 'Huevos')
  await remove(page, 'Tomates')
  for (const name of ['Leche', 'Pan', 'Huevos']) await expect(row(page, name).getByText('Sin enviar')).toBeVisible()
  await expect(page.getByRole('status').filter({ hasText: 'cambios sin enviar' })).toHaveText(/5 cambios sin enviar/)
  await expect(row(page, 'Pan')).toContainText('integral')
  await expect(checkbox(page, 'Huevos')).toBeChecked()

  // Moving around the app offline: the panel widget (D6) also reads and adds from the device.
  await page.getByRole('navigation', { name: 'Secciones de la casa' }).getByRole('link', { name: 'Panel' }).click()
  const widget = page.getByRole('region', { name: 'Lista de la compra' })
  await expect(widget).toContainText('2 productos pendientes en Súper')
  await expect(widget).toContainText('Sin conexión.')
  await expect(widget).toContainText('5 cambios sin enviar')
  await widget.getByLabel('Añadir a Súper').fill('Yogur')
  await widget.getByRole('button', { name: 'Añadir', exact: true }).click()
  await expect(widget).toContainText('3 productos pendientes en Súper')
  await widget.getByRole('link', { name: 'Abrir la lista' }).click()
  await expect(row(page, 'Yogur').getByText('Sin enviar')).toBeVisible()
  await expect(page.getByRole('status').filter({ hasText: 'cambios sin enviar' })).toHaveText(/6 cambios sin enviar/)
  // Nothing reached the server yet.
  expect(await serverItems(carla, idA)).toMatchObject([
    { name: 'Huevos', checked: false },
    { name: 'Pan', note: '', quantity: 0 },
    { name: 'Tomates' },
  ])

  await context.setOffline(false)
  await allSaved(page)
  await expect(page.getByText('Sin enviar')).toHaveCount(0)
  await expect(page.getByText(/cambios? sin enviar/)).toHaveCount(0)
  // Exactly those changes, once each.
  const items = await serverItems(carla, idA)
  expect(items.map((i) => i.name)).toEqual(['Huevos', 'Leche', 'Pan', 'Yogur'])
  expect(items).toMatchObject([
    { name: 'Huevos', checked: true, checked_by: carla.record.id },
    { name: 'Leche', note: 'sin lactosa', checked: false },
    { name: 'Pan', quantity: 2, note: 'integral', checked: false },
    { name: 'Yogur', checked: false },
  ])

  // Reloading shows the server's state, still without duplicates.
  await openList(page)
  for (const name of ['Huevos', 'Leche', 'Pan', 'Yogur']) await expect(checkbox(page, name)).toHaveCount(1)
  await expect(checkbox(page, 'Tomates')).toHaveCount(0)
  await expect(row(page, 'Huevos')).toContainText('Marcado por Carla')
  await context.close()
})

test('la cola sin enviar se guarda en el dispositivo y sobrevive a recargar la página', async ({ browser }) => {
  const page = await open(browser, stateOf(carla))
  const context = page.context()
  await openList(page)
  // The server is unreachable for the list's sync (the rest of the app still loads).
  await page.route('**/api/m/shopping/**/sync', (route) => route.abort('internetdisconnected'))
  await add(page, 'Aceite')
  await expect(page.getByText('1 cambio sin enviar')).toBeVisible()

  await page.reload()
  await expect(checkbox(page, 'Aceite')).toBeVisible()
  await expect(row(page, 'Aceite').getByText('Sin enviar')).toBeVisible()
  await expect(page.getByText('1 cambio sin enviar')).toBeVisible()
  expect((await serverItems(carla, idA)).map((i) => i.name)).not.toContain('Aceite')

  await page.unroute('**/api/m/shopping/**/sync')
  // Coming back online sends the queue at once.
  await context.setOffline(true)
  await context.setOffline(false)
  await allSaved(page)
  expect((await serverItems(carla, idA)).filter((i) => i.name === 'Aceite')).toHaveLength(1)
  await context.close()
})

test('tiempo real: lo que añade o marca un miembro aparece en el otro en segundos', async ({ browser }) => {
  const a = await open(browser, stateOf(carla))
  const b = await open(browser, stateOf(dani))
  await openList(a)
  await openList(b)

  await add(a, 'Café')
  await expect(checkbox(b, 'Café')).toBeVisible(SOON)
  await mark(b, 'Café')
  await expect(checkbox(a, 'Café')).toBeChecked(SOON)
  await expect(row(a, 'Café')).toContainText('Marcado por Dani')
  await edit(a, 'Café', { quantity: '250', unit: 'g' })
  await expect(row(b, 'Café')).toContainText('250 g', SOON)
  await remove(b, 'Café')
  await expect(checkbox(a, 'Café')).toHaveCount(0, SOON)
  await a.context().close()
  await b.context().close()
})

test('conflicto: sin conexión uno marca y otro edita la nota; al volver queda marcado y con la nota', async ({ browser }) => {
  const a = await open(browser, stateOf(carla))
  const b = await open(browser, stateOf(dani))
  await openList(a)
  await openList(b)
  await expect(checkbox(b, 'Leche')).not.toBeChecked()

  await a.context().setOffline(true)
  await b.context().setOffline(true)
  await mark(a, 'Leche')
  await edit(b, 'Leche', { note: 'de la marca de siempre' })
  await expect(row(a, 'Leche').getByText('Sin enviar')).toBeVisible()
  await expect(row(b, 'Leche').getByText('Sin enviar')).toBeVisible()

  await a.context().setOffline(false)
  await allSaved(a)
  await b.context().setOffline(false)
  await allSaved(b)

  const leche = (await serverItems(carla, idA)).filter((i) => i.name === 'Leche')
  expect(leche).toMatchObject([{ checked: true, checked_by: carla.record.id, note: 'de la marca de siempre' }])
  for (const page of [a, b]) {
    await expect(checkbox(page, 'Leche')).toBeChecked(SOON)
    await expect(row(page, 'Leche')).toContainText('de la marca de siempre', SOON)
    await expect(row(page, 'Leche')).toContainText('Marcado por Carla')
  }
  await a.context().close()
  await b.context().close()
})

test('375 px: una lista de 200 productos se ve sin desbordar, con objetivos de 44 px, y responde al marcar', async ({ browser }) => {
  // 200 products in two sync batches (the server takes at most 100 operations per request).
  const chars = 'abcdefghijklmnopqrstuvwxyz0123456789'
  const newId = () => Array.from({ length: 15 }, () => chars[Math.floor(Math.random() * chars.length)]).join('')
  const categories = ['fruit_veg', 'meat_fish', 'dairy_eggs', 'bakery', 'pantry', 'frozen', 'drinks', 'cleaning', 'hygiene', 'other']
  const names = Array.from({ length: 200 }, (_, i) => `Producto ${String(i + 1).padStart(3, '0')}`)
  for (let start = 0; start < names.length; start += 100) {
    const ops = names.slice(start, start + 100).map((name, i) => ({
      opId: `seed-${run}-${start + i}`,
      type: 'create',
      id: newId(),
      fields: { name, category: categories[(start + i) % categories.length] },
    }))
    const res = await asSession(api, dani).post(`/api/m/shopping/households/${idA}/sync`, { ops })
    expect(res.ok()).toBe(true)
    const { results } = (await res.json()) as { results: { status: string }[] }
    expect(results.every((r) => r.status === 'applied')).toBe(true)
  }

  const page = await open(browser, stateOf(dani))
  await openList(page)
  await expect(page.getByRole('checkbox', { name: /^Marcar Producto \d{3}$/ })).toHaveCount(200)
  // Nothing wider than the screen.
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(MOBILE.width)

  // Touch targets of a product row: the checkbox area and the edit button.
  const target = row(page, 'Producto 137')
  await target.scrollIntoViewIfNeeded()
  for (const box of [await target.locator('label').boundingBox(), await target.getByRole('button').boundingBox()]) {
    expect(box!.width).toBeGreaterThanOrEqual(44)
    expect(box!.height).toBeGreaterThanOrEqual(44)
  }
  for (const control of [page.getByLabel('Añadir producto'), page.getByRole('button', { name: 'Añadir', exact: true })]) {
    expect((await control.boundingBox())!.height).toBeGreaterThanOrEqual(44)
  }

  // Marking one of 200 shows at once (local first) and reaches the server.
  await mark(page, 'Producto 137')
  await expect(checkbox(page, 'Producto 137')).toBeChecked({ timeout: 1_000 })
  await expect(page.getByRole('heading', { name: /^Marcados \(\d+\)$/ })).toBeVisible()
  await allSaved(page)
  expect((await serverItems(dani, idA)).find((i) => i.name === 'Producto 137')).toMatchObject({ checked: true })
  await page.context().close()
})

test('higiene: cerrar sesión borra la lista del dispositivo y otra persona no ve nada de esta casa', async ({ browser }) => {
  // Eva logs in through the UI: loginInPage may wait for the per-IP code limit
  // (shared with the spec files that ran before), longer than the default 60 s.
  test.setTimeout(300_000)
  const page = await open(browser, stateOf(carla))
  const context = page.context()
  await openList(page)
  await expect(checkbox(page, 'Pan')).toBeVisible()
  expect(await shoppingDatabases(page)).toEqual([`hub-shopping-${carla.record.id}-${idA}`])

  // An unsent change: logging out warns first (D10) and then deletes it with the rest.
  await context.setOffline(true)
  await add(page, 'Galletas')
  await logout(page)
  const confirm = page.getByRole('dialog', { name: '¿Cerrar sesión?' })
  await expect(confirm).toContainText('Tienes 1 cambio sin enviar; si cierras sesión se perderán.')
  await confirm.getByRole('button', { name: 'Cerrar igualmente' }).click()
  await expect(page).toHaveURL(/\/login/)
  expect(await shoppingDatabases(page)).toEqual([])
  expect(await page.evaluate(() => localStorage.getItem('pocketbase_auth'))).toBeNull()
  await context.setOffline(false)
  expect((await serverItems(dani, idA)).map((i) => i.name)).not.toContain('Galletas')

  // The next person on this same browser, from another household.
  await loginInPage(page, evaEmail)
  await expect(page).toHaveURL(new RegExp(`/h/${idB}$`))
  await openList(page, idB)
  await expect(page.getByText('La lista está vacía')).toBeVisible()
  for (const name of ['Pan', 'Leche', 'Huevos', 'Galletas']) await expect(page.getByText(name, { exact: true })).toHaveCount(0)
  const eva = await sessionIn(page)
  expect(await shoppingDatabases(page)).toEqual([`hub-shopping-${eva.record.id}-${idB}`])

  // Carla's household, by URL and by the API with Eva's session: nothing.
  await page.goto(listPath(idA))
  await expect(page).toHaveURL(/\/\?switch=true$/)
  await expect(page.getByText('Pan', { exact: true })).toHaveCount(0)
  expect(await serverItems(eva, idA)).toEqual([])
  const sync = await asSession(api, eva).post(`/api/m/shopping/households/${idA}/sync`, {
    ops: [{ opId: `intruder-${run}`, type: 'create', id: 'intruder0000001', fields: { name: 'Intruso' } }],
  })
  expect(sync.status()).toBe(403)
  expect(await shoppingDatabases(page)).toEqual([`hub-shopping-${eva.record.id}-${idB}`])
  await context.close()
})
