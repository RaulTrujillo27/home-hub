import { readFile } from 'node:fs/promises'
import { expect, test, type APIRequestContext, type Browser, type Page } from '@playwright/test'
import { ADMIN_EMAIL, WEB_URL } from './support/env'
import { apiLogin, asSession, stateOf, type Session, type State } from './support/seed'

// E6 Gastos de la casa (#89) against the real server + the production build, at
// 375 px: two members of the same household share the log, the report adds up,
// categories move their entries, the panel widget, the CSV, and isolation from
// another household and with the module turned off.
// Serial and sharing sessions: the server limits login codes per IP.
test.describe.configure({ mode: 'serial' })

const run = Date.now().toString(36)
const anaEmail = `ana.gastos.${run}@example.test`
const betoEmail = `beto.gastos.${run}@example.test`
const evaEmail = `eva.gastos.${run}@example.test`
const MOBILE = { width: 375, height: 740 }
const TIME_ZONE = 'Europe/Madrid'
/** "YYYY-MM" of today in the households' zone (all entries are dated today). */
const MONTH = new Intl.DateTimeFormat('en-CA', { timeZone: TIME_ZONE, year: 'numeric', month: '2-digit' }).format(new Date())
const EVA_ENTRY = `Gasto de Eva ${run}`

let api: APIRequestContext
let admin: ReturnType<typeof asSession>
let ana: Session
let beto: Session
let eva: Session
let idA = ''
let idB = ''

type ServerEntry = { id: string; amount: number; description: string; category: string; paid_by: string }
type ServerCategory = { id: string; name: string; is_default: boolean }
type Report = {
  total: number
  count: number
  byCategory: { name: string; total: number }[]
  byPerson: { user: string; total: number }[]
  unassigned: number
}

/** Entries of a household as the server has them, read with `session`. */
async function serverEntries(session: Session, household: string): Promise<ServerEntry[]> {
  const res = await asSession(api, session).get('/api/collections/expense_entries/records', {
    filter: `household="${household}"`,
    perPage: '500',
    sort: 'description',
  })
  expect(res.ok()).toBe(true)
  return ((await res.json()) as { items: ServerEntry[] }).items
}

async function serverCategories(session: Session, household: string): Promise<ServerCategory[]> {
  const res = await asSession(api, session).get('/api/collections/expense_categories/records', {
    filter: `household="${household}"`,
    perPage: '100',
  })
  expect(res.ok()).toBe(true)
  return ((await res.json()) as { items: ServerCategory[] }).items
}

async function serverReport(session: Session, household: string): Promise<Report> {
  const res = await asSession(api, session).get(`/api/m/expenses/households/${household}/report`, { month: MONTH })
  expect(res.ok()).toBe(true)
  return (await res.json()) as Report
}

/** "45,20" for 4520 cents (amounts in these tests stay under 1.000 €, so no grouping). */
const amountText = (cents: number) => `${Math.floor(cents / 100)},${String(cents % 100).padStart(2, '0')}`
/** The amount as the app shows it: "45,20 €" (Intl puts a no-break space before the sign). */
const money = (cents: number) => new RegExp(`(^|[^\\d.,])${amountText(cents)}\\s€`)
/** "45,20 €" → 4520, from the text on screen. */
function centsOf(text: string): number {
  const m = /(\d[\d.]*),(\d{2})\s€/.exec(text)
  expect(m, `importe en «${text}»`).toBeTruthy()
  return Number(m![1]!.replace(/\./g, '')) * 100 + Number(m![2])
}

async function open(browser: Browser, state: State): Promise<Page> {
  const context = await browser.newContext({ storageState: state, viewport: MOBILE })
  return context.newPage()
}

const pagePath = (household: string) => `/h/${household}/expenses`
const tab = (page: Page, name: 'Gastos' | 'Informe' | 'Categorías') =>
  page.getByRole('group', { name: 'Sección' }).getByRole('button', { name, exact: true })
const entriesRegion = (page: Page) => page.getByRole('region', { name: 'Gastos del mes' })
const entryRow = (page: Page, description: string) => entriesRegion(page).getByRole('button', { name: new RegExp(description) })

async function openExpenses(page: Page, household = idA) {
  await page.goto(pagePath(household))
  await expect(page.getByRole('heading', { name: 'Gastos', level: 1 })).toBeVisible()
  await expect(entriesRegion(page).getByText('Cargando gastos…')).toHaveCount(0)
}

type Draft = { amount: string; description: string; category?: string; paidBy?: string }

/** Fills the entry form in `dialog` (category and payer by option value) and saves. */
async function fillEntry(page: Page, dialogName: 'Añadir gasto' | 'Editar gasto', d: Partial<Draft>) {
  const sheet = page.getByRole('dialog', { name: dialogName })
  if (d.amount !== undefined) await sheet.getByLabel('Importe (€)').fill(d.amount)
  if (d.description !== undefined) await sheet.getByLabel('Descripción').fill(d.description)
  if (d.category !== undefined) await sheet.getByLabel('Categoría').selectOption(d.category)
  if (d.paidBy !== undefined) await sheet.getByLabel('Pagado por').selectOption(d.paidBy)
  await sheet.getByRole('button', { name: dialogName === 'Añadir gasto' ? 'Guardar' : 'Guardar cambios', exact: true }).click()
  await expect(sheet).toHaveCount(0)
}

async function addEntry(page: Page, d: Draft) {
  await page.getByRole('main').getByRole('button', { name: 'Añadir gasto' }).first().click()
  await fillEntry(page, 'Añadir gasto', d)
  await expect(entryRow(page, d.description)).toBeVisible()
}

/** Sum of the amounts of the rows on screen. */
async function visibleSum(page: Page): Promise<number> {
  const rows = await entriesRegion(page).getByRole('listitem').allInnerTexts()
  return rows.reduce((sum, text) => sum + centsOf(text), 0)
}

test.beforeAll(async ({ playwright }) => {
  // Waiting for the server's code limits may take up to a few minutes when other spec files ran first.
  test.setTimeout(420_000)
  api = await playwright.request.newContext({ baseURL: WEB_URL })
  admin = asSession(api, await apiLogin(api, ADMIN_EMAIL))
  idA = await admin.createHousehold(`Casa Gastos ${run}`)
  await admin.addMember(idA, anaEmail, 'Ana')
  await admin.addMember(idA, betoEmail, 'Beto')
  await admin.enableModule(idA, 'expenses')
  // Someone of another household, with expenses of their own.
  idB = await admin.createHousehold(`Casa Ajena ${run}`)
  await admin.addMember(idB, evaEmail, 'Eva')
  await admin.enableModule(idB, 'expenses')
  ana = await apiLogin(api, anaEmail)
  beto = await apiLogin(api, betoEmail)
  eva = await apiLogin(api, evaEmail)
  const evaOther = (await serverCategories(eva, idB)).find((c) => c.is_default)!
  const created = await asSession(api, eva).post('/api/collections/expense_entries/records', {
    household: idB,
    amount: 99_900,
    description: EVA_ENTRY,
    category: evaOther.id,
    date: new Date().toISOString(),
    paid_by: eva.record.id,
  })
  expect(created.ok()).toBe(true)
})

test.afterAll(async () => {
  await api?.dispose()
})

test('dos miembros: A apunta gastos; B los ve, edita y borra; el informe del mes cuadra con lo visible', async ({ browser }) => {
  const cats = await serverCategories(ana, idA)
  const cat = (name: string) => cats.find((c) => c.name === name)!.id

  const a = await open(browser, stateOf(ana))
  await openExpenses(a)
  await expect(a.getByRole('heading', { name: /^Aún no hay gastos en / })).toBeVisible()
  await addEntry(a, { amount: '45,20', description: 'Compra semanal', category: cat('Supermercado') })
  await addEntry(a, { amount: '60', description: 'Factura de la luz', category: cat('Suministros') })
  await addEntry(a, { amount: '30,00', description: 'Cena fuera', category: cat('Restaurantes') })
  await expect(entryRow(a, 'Compra semanal')).toContainText('Supermercado · Ana')
  await expect(entriesRegion(a)).toContainText(money(13_520))
  await a.context().close()

  const b = await open(browser, stateOf(beto))
  await openExpenses(b)
  for (const d of ['Compra semanal', 'Factura de la luz', 'Cena fuera']) await expect(entryRow(b, d)).toBeVisible()
  // Beto edits Ana's dinner: another amount and nobody in particular paid it.
  await entryRow(b, 'Cena fuera').click()
  await expect(b.getByRole('dialog', { name: 'Editar gasto' }).getByLabel('Importe (€)')).toHaveValue('30,00')
  await fillEntry(b, 'Editar gasto', { amount: '32,50', paidBy: '' })
  await expect(entryRow(b, 'Cena fuera')).toContainText('Restaurantes · Sin indicar')
  await expect(entryRow(b, 'Cena fuera')).toContainText(money(3_250))
  // …and deletes the electricity bill, after confirming.
  await entryRow(b, 'Factura de la luz').click()
  const sheet = b.getByRole('dialog', { name: 'Editar gasto' })
  await sheet.getByRole('button', { name: 'Borrar gasto' }).click()
  await expect(sheet).toContainText('¿Borrar «Factura de la luz» de')
  await sheet.getByRole('button', { name: 'Sí, borrar' }).click()
  await expect(sheet).toHaveCount(0)
  await expect(entryRow(b, 'Factura de la luz')).toHaveCount(0)
  await b.context().close()

  // Ana sees Beto's changes; the month total is the sum of what is listed.
  const page = await open(browser, stateOf(ana))
  await openExpenses(page)
  await expect(entriesRegion(page).getByRole('listitem')).toHaveCount(2)
  const total = await visibleSum(page)
  expect(total).toBe(7_770)
  await expect(entriesRegion(page)).toContainText(money(total))

  await tab(page, 'Informe').click()
  const report = page.getByRole('region', { name: 'Informe' })
  await expect(report).toContainText(money(total))
  const byCategory = report.getByRole('list', { name: 'Por categoría' })
  await expect(byCategory.getByRole('listitem')).toHaveCount(2)
  await expect(byCategory.getByRole('listitem').filter({ hasText: 'Supermercado' })).toContainText(money(4_520))
  await expect(byCategory.getByRole('listitem').filter({ hasText: 'Restaurantes' })).toContainText(money(3_250))
  const byPerson = report.getByRole('list', { name: 'Por persona' })
  await expect(byPerson.getByRole('listitem').filter({ hasText: 'Ana' })).toContainText(money(4_520))
  await expect(byPerson.getByRole('listitem').filter({ hasText: 'Sin indicar' })).toContainText(money(3_250))

  // The server agrees with the screen and keeps who wrote and who edited.
  const entries = await serverEntries(ana, idA)
  expect(entries.map((e) => e.description)).toEqual(['Cena fuera', 'Compra semanal'])
  expect(entries).toMatchObject([
    { amount: 3_250, paid_by: '', category: cat('Restaurantes') },
    { amount: 4_520, paid_by: ana.record.id, category: cat('Supermercado') },
  ])
  expect(await serverReport(ana, idA)).toMatchObject({ total: 7_770, count: 2, unassigned: 3_250 })
  await page.context().close()
})

test('categorías: crear una, apuntar un gasto en ella y borrarla moviendo sus gastos a «Otros»; el informe lo refleja', async ({ browser }) => {
  const page = await open(browser, stateOf(beto))
  await openExpenses(page)
  await tab(page, 'Categorías').click()
  await page.getByRole('button', { name: 'Nueva categoría' }).click()
  const create = page.getByRole('dialog', { name: 'Nueva categoría' })
  await create.getByLabel('Nombre').fill('Mascotas')
  await create.getByLabel('Icono (un emoji, opcional)').fill('🐶')
  await create.getByRole('button', { name: 'Guardar' }).click()
  await expect(create).toHaveCount(0)
  const list = page.getByRole('list', { name: 'Categorías' })
  await expect(list.getByRole('listitem').last()).toContainText('Mascotas')

  const pets = (await serverCategories(beto, idA)).find((c) => c.name === 'Mascotas')!
  await tab(page, 'Gastos').click()
  await addEntry(page, { amount: '18', description: 'Pienso', category: pets.id })
  await expect(entryRow(page, 'Pienso')).toContainText('Mascotas · Beto')

  await tab(page, 'Informe').click()
  const byCategory = page.getByRole('region', { name: 'Informe' }).getByRole('list', { name: 'Por categoría' })
  await expect(byCategory.getByRole('listitem').filter({ hasText: 'Mascotas' })).toContainText(money(1_800))
  await expect(byCategory.getByRole('listitem').filter({ hasText: 'Otros' })).toHaveCount(0)

  // «Otros» cannot be deleted; «Mascotas» can, and its entry moves to «Otros» (the default target).
  await tab(page, 'Categorías').click()
  await page.getByRole('button', { name: 'Editar Otros' }).click()
  const other = page.getByRole('dialog', { name: 'Editar categoría' })
  await expect(other).toContainText('«Otros» no se puede borrar')
  await expect(other.getByRole('button', { name: 'Borrar categoría' })).toHaveCount(0)
  await other.getByRole('button', { name: 'Cancelar' }).click()

  await page.getByRole('button', { name: 'Editar Mascotas' }).click()
  const edit = page.getByRole('dialog', { name: 'Editar categoría' })
  await edit.getByRole('button', { name: 'Borrar categoría' }).click()
  await expect(edit.getByLabel('Mover sus gastos a')).toHaveValue((await serverCategories(beto, idA)).find((c) => c.is_default)!.id)
  await edit.getByRole('button', { name: 'Sí, borrar' }).click()
  await expect(edit).toHaveCount(0)
  await expect(page.getByRole('status').filter({ hasText: 'Categoría borrada. 1 gasto movido a Otros.' })).toBeAttached()
  await expect(list.getByText('Mascotas')).toHaveCount(0)

  await tab(page, 'Informe').click()
  await expect(byCategory.getByRole('listitem').filter({ hasText: 'Mascotas' })).toHaveCount(0)
  await expect(byCategory.getByRole('listitem').filter({ hasText: 'Otros' })).toContainText(money(1_800))
  await tab(page, 'Gastos').click()
  await expect(entryRow(page, 'Pienso')).toContainText('Otros · Beto')
  expect((await serverEntries(beto, idA)).find((e) => e.description === 'Pienso')?.category).toBe(
    (await serverCategories(beto, idA)).find((c) => c.is_default)!.id,
  )
  await page.context().close()
})

test('panel: el widget muestra el total del mes y «Añadir gasto» abre el formulario', async ({ browser }) => {
  const before = (await serverReport(ana, idA)).total
  const page = await open(browser, stateOf(ana))
  await page.goto(`/h/${idA}`)
  const widget = page.getByRole('region', { name: 'Gastos' })
  await expect(widget).toContainText('Gastado este mes:')
  await expect(widget).toContainText(money(before))
  await expect(widget).toContainText('Más gasto:')

  await widget.getByRole('button', { name: 'Añadir gasto' }).click()
  const sheet = page.getByRole('dialog', { name: 'Añadir gasto' })
  await expect(sheet.getByLabel('Importe (€)')).toBeFocused()
  await sheet.getByLabel('Importe (€)').fill('3,40')
  await sheet.getByLabel('Descripción').fill('Café')
  await sheet.getByRole('button', { name: 'Guardar', exact: true }).click()
  await expect(sheet).toHaveCount(0)
  await expect(widget).toContainText(money(before + 340))

  await widget.getByRole('link', { name: 'Ver gastos' }).click()
  await expect(page).toHaveURL(new RegExp(`${pagePath(idA)}$`))
  await expect(entryRow(page, 'Café')).toContainText('Supermercado · Ana')
  await page.context().close()
})

test('CSV: «Exportar CSV» descarga los gastos del mes, solo de esta casa', async ({ browser }) => {
  const entries = await serverEntries(ana, idA)
  const page = await open(browser, stateOf(ana))
  await openExpenses(page)
  await tab(page, 'Informe').click()
  const downloading = page.waitForEvent('download')
  await page.getByRole('button', { name: 'Exportar CSV' }).click()
  const download = await downloading
  expect(download.suggestedFilename()).toBe(`gastos-${MONTH}.csv`)
  const csv = await readFile((await download.path())!, 'utf8')

  expect(csv.startsWith('﻿')).toBe(true)
  const lines = csv.slice(1).trimEnd().split('\r\n')
  expect(lines[0]).toBe('Fecha;Descripción;Categoría;Pagado por;Importe')
  const rows = lines.slice(1).map((l) => l.split(';'))
  expect(rows).toHaveLength(entries.length)
  expect(rows.map((r) => r[1]).sort()).toEqual(entries.map((e) => e.description).sort())
  expect(rows.map((r) => r[4]).sort()).toEqual(entries.map((e) => amountText(e.amount)).sort())
  expect(rows.find((r) => r[1] === 'Cena fuera')).toEqual([expect.stringMatching(/^\d{2}\/\d{2}\/\d{4}$/), 'Cena fuera', 'Restaurantes', 'Sin indicar', '32,50'])
  expect(csv).not.toContain(EVA_ENTRY)
  expect(csv).not.toContain('999,00')
  // Never an email in the export.
  expect(csv).not.toContain('@')
  await page.context().close()
})

test('aislamiento: alguien de otra casa no ve ni abre los gastos; con el módulo desactivado no se entra', async ({ browser }) => {
  const entries = await serverEntries(ana, idA)
  const page = await open(browser, stateOf(eva))
  // Her own household: only her entry.
  await openExpenses(page, idB)
  await expect(entryRow(page, EVA_ENTRY)).toBeVisible()
  await expect(entriesRegion(page).getByRole('listitem')).toHaveCount(1)
  for (const e of entries) await expect(page.getByText(e.description, { exact: true })).toHaveCount(0)

  // Ana's household by URL: back to the selector, nothing of it on screen.
  await page.goto(pagePath(idA))
  await expect(page).toHaveURL(/\/\?switch=true$/)
  for (const e of entries) await expect(page.getByText(e.description, { exact: true })).toHaveCount(0)

  // …and through the API with Eva's session.
  const asEva = asSession(api, eva)
  expect(await serverEntries(eva, idA)).toEqual([])
  expect(await serverCategories(eva, idA)).toEqual([])
  expect((await asEva.get(`/api/collections/expense_entries/records/${entries[0]!.id}`)).status()).toBe(404)
  expect((await asEva.get(`/api/m/expenses/households/${idA}/report`, { month: MONTH })).status()).toBe(403)
  expect((await asEva.get(`/api/m/expenses/households/${idA}/export.csv`, { month: MONTH })).status()).toBe(403)
  const intruder = await asEva.post('/api/collections/expense_entries/records', {
    household: idA,
    amount: 100,
    description: 'Intruso',
    category: entries[0]!.category,
    date: new Date().toISOString(),
  })
  expect(intruder.status()).toBe(400)
  expect((await serverEntries(ana, idA)).map((e) => e.description)).not.toContain('Intruso')
  await page.context().close()

  // The module turned off in Ana's household: no page, no widget, no API; the data stays.
  await admin.disableModule(idA, 'expenses')
  const member = await open(browser, stateOf(ana))
  await member.goto(`/h/${idA}`)
  await expect(member.getByText('Aún no hay módulos activos')).toBeVisible()
  await expect(member.getByRole('region', { name: 'Gastos' })).toHaveCount(0)
  await member.goto(pagePath(idA))
  await expect(member.getByRole('heading', { name: 'Este módulo no está activo en esta casa' })).toBeVisible()
  for (const e of entries) await expect(member.getByText(e.description, { exact: true })).toHaveCount(0)
  expect((await asSession(api, ana).get(`/api/m/expenses/households/${idA}/report`, { month: MONTH })).status()).toBe(403)
  expect(await serverEntries(ana, idA)).toEqual([])
  await member.context().close()

  await admin.enableModule(idA, 'expenses')
  expect((await serverEntries(ana, idA)).map((e) => e.id)).toEqual(entries.map((e) => e.id))
})
