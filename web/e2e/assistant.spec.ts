import { expect, test, type APIRequestContext, type Browser, type Page } from '@playwright/test'
import { ADMIN_EMAIL, WEB_URL } from './support/env'
import { apiLogin, asSession, stateOf, type Session } from './support/seed'

// Assistant (#164, #165) against the real server + the production build, at
// 375 px, with the fake engine of e2e/launch.mjs (a deterministic llama.cpp
// stand-in): the panel widget hands the sentence over without the URL, the
// person corrects one card and saves all of them, and they land in the
// shopping list, the calendar and the chores.
test.describe.configure({ mode: 'serial' })

const run = Date.now().toString(36)
const anaEmail = `ana.asistente.${run}@example.test`
const luisEmail = `luis.asistente.${run}@example.test`
const MOBILE = { width: 375, height: 740 }
const SENTENCE = 'compra leche, el martes dentista a las 17 y que Luis saque la basura los jueves'

let api: APIRequestContext
let ana: Session
let luis: Session
let house = ''

type Item = { name: string; household: string }
type ServerEvent = { title: string; all_day: boolean; members: string[] }
type ServerTask = { title: string; repeat: string; weekdays: string[]; assign_mode: string; assignees: string[] }

async function records<T>(collection: string): Promise<T[]> {
  const res = await asSession(api, ana).get(`/api/collections/${collection}/records`, { filter: `household="${house}"`, perPage: '200' })
  expect(res.ok(), `${collection}: HTTP ${res.status()}`).toBe(true)
  return ((await res.json()) as { items: T[] }).items
}

async function open(browser: Browser): Promise<Page> {
  const context = await browser.newContext({ storageState: stateOf(ana), viewport: MOBILE })
  return context.newPage()
}

test.beforeAll(async ({ playwright }) => {
  test.setTimeout(420_000)
  api = await playwright.request.newContext({ baseURL: WEB_URL })
  const admin = asSession(api, await apiLogin(api, ADMIN_EMAIL))
  house = await admin.createHousehold(`Casa Asistente ${run}`)
  await admin.addMember(house, anaEmail, 'Ana')
  await admin.addMember(house, luisEmail, 'Luis')
  for (const id of ['shopping', 'calendar', 'chores', 'assistant']) await admin.enableModule(house, id)
  ana = await apiLogin(api, anaEmail)
  luis = await apiLogin(api, luisEmail)
})

test.afterAll(async () => {
  await api?.dispose()
})

test('proponer desde el panel → corregir una tarjeta → guardar todo', async ({ browser }) => {
  const page = await open(browser)
  await page.goto(`/h/${house}`)
  const widget = page.getByRole('region', { name: 'Asistente' })
  await widget.getByRole('textbox', { name: 'Apunta algo…' }).fill(SENTENCE)
  await widget.getByRole('button', { name: 'Apuntar' }).click()

  // The sentence arrives in memory: never in the URL.
  await expect(page).toHaveURL(new RegExp(`/h/${house}/assistant$`))
  await expect(page.getByRole('heading', { level: 1, name: 'Asistente' })).toBeVisible()
  const box = page.getByRole('textbox', { name: '¿Qué hay que apuntar?' })
  await expect(box).toHaveValue(SENTENCE)
  expect(page.url()).not.toContain('leche')

  await page.getByRole('button', { name: 'Proponer' }).click()
  const list = page.getByRole('list', { name: 'Propuestas' })
  const cards = list.getByRole('listitem')
  await expect(cards).toHaveCount(3)
  await expect(cards.nth(0)).toContainText('Leche')
  await expect(cards.nth(1)).toContainText('Dentista')
  await expect(cards.nth(1)).toContainText('martes')
  await expect(cards.nth(1)).toContainText('17:00')
  await expect(cards.nth(2)).toContainText('los jueves')
  await expect(cards.nth(2)).toContainText('Luis')
  await expect(page.getByRole('status', { name: 'Estado del asistente' })).toHaveText('Hay 3 cosas para revisar.')
  // Nothing saved yet (CA-13).
  expect(await records<Item>('shopping_items')).toHaveLength(0)
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(MOBILE.width)

  // Correct the shopping card.
  await cards.nth(0).getByRole('button', { name: 'Corregir: Leche' }).click()
  await cards.nth(0).getByLabel('Producto').fill('Leche sin lactosa')
  await cards.nth(0).getByLabel('Cantidad').fill('2')
  await cards.nth(0).getByRole('button', { name: 'Listo: Leche sin lactosa' }).click()
  await expect(cards.nth(0)).toContainText('Leche sin lactosa')

  await page.getByRole('button', { name: 'Guardar todo' }).click()
  await expect(page.getByRole('heading', { name: 'Guardado' })).toBeVisible()
  await expect(list).toHaveCount(0)
  await expect(box).toHaveValue('')

  const items = await records<Item & { quantity: number }>('shopping_items')
  expect(items.map((i) => [i.name, i.quantity])).toEqual([['Leche sin lactosa', 2]])
  const events = await records<ServerEvent>('calendar_events')
  expect(events).toHaveLength(1)
  expect(events[0]).toMatchObject({ title: 'Dentista', all_day: false })
  const tasks = await records<ServerTask>('chores_tasks')
  expect(tasks).toHaveLength(1)
  expect(tasks[0]).toMatchObject({ title: 'Sacar la basura', repeat: 'weekdays', weekdays: ['thu'], assign_mode: 'fixed', assignees: [luis.record.id] })

  // Links to what was created.
  await page.getByRole('link', { name: 'Ver la compra' }).click()
  await expect(page).toHaveURL(new RegExp(`/h/${house}/shopping$`))
  await expect(page.getByText('Leche sin lactosa')).toBeVisible()
  await page.context().close()
})

test('nada que apuntar: el motor no entiende la frase y no se guarda nada', async ({ browser }) => {
  const page = await open(browser)
  await page.goto(`/h/${house}/assistant`)
  await page.getByRole('textbox', { name: '¿Qué hay que apuntar?' }).fill('hola, qué tal')
  await page.getByRole('button', { name: 'Proponer' }).click()
  await expect(page.getByRole('heading', { name: 'No he entendido nada que apuntar.' })).toBeVisible()
  await expect(page.getByRole('button', { name: 'Guardar todo' })).toHaveCount(0)
  await page.context().close()
})
