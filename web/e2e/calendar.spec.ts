import { expect, test, type APIRequestContext, type Browser, type Locator, type Page } from '@playwright/test'
import { ADMIN_EMAIL, WEB_URL } from './support/env'
import { apiLogin, asSession, stateOf, type Session, type State } from './support/seed'

// Calendario (#131, phase #134) against the real server + the production
// build, at 375 px: two members share a weekly event (month, agenda, widget),
// change "solo este día" and "todos los días", delete one day; isolation from
// another household on screen and through the API; read-only without network
// with the app open; the module turned off.
// Serial and sharing sessions: the server limits login codes per IP.
test.describe.configure({ mode: 'serial' })

const run = Date.now().toString(36)
const anaEmail = `ana.calendario.${run}@example.test`
const betoEmail = `beto.calendario.${run}@example.test`
const evaEmail = `eva.calendario.${run}@example.test`
const MOBILE = { width: 375, height: 740 }
const TIME_ZONE = 'Europe/Madrid'
const SWIM = `Natación ${run}`
const SWIM_ONE = `Natación en la piscina cubierta ${run}`
const PLACE = 'Polideportivo'
const EVA_EVENT = `Evento de Eva ${run}`

/** "YYYY-MM-DD" of an instant in the households' zone. */
const dayIn = (ms: number) => new Intl.DateTimeFormat('en-CA', { timeZone: TIME_ZONE }).format(new Date(ms))
const addDays = (day: string, n: number) => new Date(Date.parse(`${day}T12:00:00Z`) + n * 86_400_000).toISOString().slice(0, 10)
/** "martes, 8 de diciembre" (as the month grid and its day list name a day). */
const dayLabel = (day: string) =>
  new Intl.DateTimeFormat('es-ES', { weekday: 'long', day: 'numeric', month: 'long', timeZone: 'UTC' }).format(new Date(`${day}T12:00:00Z`))

let api: APIRequestContext
let admin: ReturnType<typeof asSession>
let ana: Session
let beto: Session
let eva: Session
let idA = ''
let idB = ''
let today = ''

type Occurrence = { event: string; day: string; title: string; location: string; members: string[]; recurring: boolean; exception: string; all_day: boolean }
type ServerEvent = { id: string; title: string; repeat: string; location: string; members: string[] }

async function occurrences(session: Session, household: string, from = today, to = addDays(today, 59)): Promise<Occurrence[]> {
  const res = await asSession(api, session).get(`/api/m/calendar/households/${household}/occurrences`, { from, to })
  expect(res.ok(), `apariciones: HTTP ${res.status()}`).toBe(true)
  return ((await res.json()) as { items: Occurrence[] }).items
}

async function serverEvents(session: Session, household: string): Promise<ServerEvent[]> {
  const res = await asSession(api, session).get('/api/collections/calendar_events/records', { filter: `household="${household}"`, perPage: '200', sort: 'title' })
  expect(res.ok()).toBe(true)
  return ((await res.json()) as { items: ServerEvent[] }).items
}

async function open(browser: Browser, state: State): Promise<Page> {
  const context = await browser.newContext({ storageState: state, viewport: MOBILE })
  return context.newPage()
}

const pagePath = (household: string) => `/h/${household}/calendar`
const main = (page: Page) => page.getByRole('main')
const notice = (scope: Page | Locator, text: string) => expect(scope.getByRole('status').filter({ hasText: text }).first()).toBeAttached()

async function openCalendar(page: Page, household = idA) {
  await page.goto(pagePath(household))
  await expect(page.getByRole('heading', { name: 'Calendario', level: 1 })).toBeVisible()
  await expect(page.getByText('Cargando calendario…')).toHaveCount(0)
}

/** Chooses a day in the month grid and returns its list of events. */
async function pickDay(page: Page, day: string): Promise<Locator> {
  await main(page).getByRole('button', { name: new RegExp(`^${dayLabel(day)}:`) }).click()
  return main(page).getByRole('list', { name: `Eventos del ${dayLabel(day)}` })
}

/** Opens the detail of `title` on `day` (month view). */
async function openDetail(page: Page, day: string, title: string): Promise<Locator> {
  const list = await pickDay(page, day)
  await list.getByRole('button', { name: new RegExp(title) }).click()
  const sheet = page.getByRole('dialog')
  await expect(sheet.getByText('Cargando evento…')).toHaveCount(0)
  return sheet
}

test.beforeAll(async ({ playwright }) => {
  // Waiting for the server's code limits may take up to a few minutes when other spec files ran first.
  test.setTimeout(420_000)
  api = await playwright.request.newContext({ baseURL: WEB_URL })
  admin = asSession(api, await apiLogin(api, ADMIN_EMAIL))
  idA = await admin.createHousehold(`Casa Calendario ${run}`)
  await admin.addMember(idA, anaEmail, 'Ana')
  await admin.addMember(idA, betoEmail, 'Beto')
  await admin.enableModule(idA, 'calendar')
  // Someone of another household, with an event of her own.
  idB = await admin.createHousehold(`Casa Ajena ${run}`)
  await admin.addMember(idB, evaEmail, 'Eva')
  await admin.enableModule(idB, 'calendar')
  ana = await apiLogin(api, anaEmail)
  beto = await apiLogin(api, betoEmail)
  eva = await apiLogin(api, evaEmail)
  today = dayIn(Date.now())
  const res = await asSession(api, eva).post('/api/collections/calendar_events/records', {
    household: idB, title: EVA_EVENT, all_day: true, start: today, end: today, repeat: 'none', members: [], color: 'blue', reminder: 'none',
  })
  expect(res.ok(), `evento de Eva: HTTP ${res.status()}`).toBe(true)
})

test.afterAll(async () => {
  await api?.dispose()
})

test('A crea un evento semanal para B y sale en el mes, la agenda y el widget', async ({ browser }) => {
  const page = await open(browser, stateOf(ana))
  await openCalendar(page)
  await main(page).getByRole('button', { name: 'Nuevo evento' }).click()
  const sheet = page.getByRole('dialog', { name: 'Nuevo evento' })
  await expect(sheet.getByLabel('Título')).toBeFocused()
  await sheet.getByLabel('Título').fill(SWIM)
  await sheet.getByRole('checkbox', { name: 'Todo el día' }).check()
  await expect(sheet.getByLabel('Primer día')).toHaveValue(today)
  await sheet.getByLabel('Se repite').selectOption('weekly')
  await expect(sheet.getByText(/^Cada semana, los /)).toBeVisible()
  await sheet.getByRole('checkbox', { name: 'Beto' }).check()
  await sheet.getByRole('button', { name: 'Guardar', exact: true }).click()
  await expect(sheet).toHaveCount(0)
  await notice(page, 'Evento creado.')

  // Month: today and the same weekday a week later.
  await expect((await pickDay(page, today)).getByRole('button', { name: new RegExp(SWIM) })).toBeVisible()
  await expect((await pickDay(page, addDays(today, 7))).getByRole('button', { name: new RegExp(SWIM) })).toBeVisible()

  // Agenda: once a week in the next 60 days (today, +7 … +56).
  await main(page).getByRole('button', { name: 'Agenda', exact: true }).click()
  await expect(main(page).getByRole('list', { name: 'Hoy' })).toContainText(SWIM)
  await expect(main(page).getByRole('listitem').filter({ hasText: SWIM })).toHaveCount(9)

  // The server agrees: weekly, for Beto, nine days in the next 60.
  const [event] = (await serverEvents(ana, idA)).filter((e) => e.title === SWIM)
  expect(event).toMatchObject({ repeat: 'weekly', members: [beto.record.id] })
  const items = (await occurrences(ana, idA)).filter((o) => o.event === event!.id)
  expect(items.map((o) => o.day)).toEqual(Array.from({ length: 9 }, (_, i) => addDays(today, i * 7)))

  // Panel widget: today, all day.
  await page.goto(`/h/${idA}`)
  const widget = page.getByRole('region', { name: 'Calendario' })
  const row = widget.getByRole('list', { name: 'Próximos eventos' }).getByRole('listitem').filter({ hasText: SWIM })
  await expect(row).toContainText('Hoy · Todo el día')
  await widget.getByRole('link', { name: 'Ver calendario' }).click()
  await expect(page).toHaveURL(new RegExp(`${pagePath(idA)}$`))
  await page.context().close()
})

test('B cambia «Solo este día», luego «Todos los días» y borra una aparición', async ({ browser }) => {
  const [event] = (await serverEvents(beto, idA)).filter((e) => e.title === SWIM)
  const nextWeek = addDays(today, 7)
  const inTwoWeeks = addDays(today, 14)
  const page = await open(browser, stateOf(beto))
  await openCalendar(page)

  // Solo este día: only next week's changes its title.
  let sheet = await openDetail(page, nextWeek, SWIM)
  await expect(sheet.getByRole('list', { name: 'Quién' })).toContainText('Tú')
  await sheet.getByRole('button', { name: 'Editar' }).click()
  await sheet.getByRole('button', { name: 'Solo este día' }).click()
  await expect(page.getByRole('dialog', { name: 'Editar este día' })).toBeVisible()
  await sheet.getByLabel('Título').fill(SWIM_ONE)
  await sheet.getByRole('button', { name: 'Guardar cambios' }).click()
  await expect(page.getByRole('dialog')).toHaveCount(0)
  await notice(page, 'Cambios guardados.')
  await expect((await pickDay(page, nextWeek)).getByRole('button', { name: new RegExp(SWIM_ONE) })).toBeVisible()
  await expect((await pickDay(page, today)).getByRole('button', { name: new RegExp(`^${SWIM}`) })).toBeVisible()
  let items = (await occurrences(beto, idA)).filter((o) => o.event === event!.id)
  expect(items.find((o) => o.day === nextWeek)).toMatchObject({ title: SWIM_ONE })
  expect(items.find((o) => o.day === nextWeek)!.exception).not.toBe('')
  expect(items.filter((o) => o.title === SWIM)).toHaveLength(8)

  // Todos los días: the place of the whole series (the time does not change, nothing is lost).
  sheet = await openDetail(page, today, SWIM)
  await sheet.getByRole('button', { name: 'Editar' }).click()
  await sheet.getByRole('button', { name: 'Todos los días' }).click()
  await expect(page.getByRole('dialog', { name: 'Editar todos los días' })).toBeVisible()
  await sheet.getByLabel('Lugar (opcional)').fill(PLACE)
  await sheet.getByRole('button', { name: 'Guardar cambios' }).click()
  await expect(page.getByRole('dialog')).toHaveCount(0)
  await notice(page, 'Cambios guardados.')
  expect((await serverEvents(beto, idA)).find((e) => e.id === event!.id)).toMatchObject({ title: SWIM, location: PLACE })
  items = (await occurrences(beto, idA)).filter((o) => o.event === event!.id)
  for (const o of items.filter((x) => !x.exception)) expect(o.location).toBe(PLACE)

  // Delete one day: the one two weeks from now, only that one.
  sheet = await openDetail(page, inTwoWeeks, SWIM)
  await sheet.getByRole('button', { name: 'Borrar' }).click()
  await sheet.getByRole('button', { name: 'Solo este día' }).click()
  await expect(page.getByRole('dialog')).toHaveCount(0)
  await notice(page, 'Día borrado.')
  await expect(await pickDay(page, inTwoWeeks)).toHaveCount(0)
  await expect(main(page).getByText('Nada este día')).toBeVisible()
  items = (await occurrences(beto, idA)).filter((o) => o.event === event!.id)
  expect(items.map((o) => o.day)).not.toContain(inTwoWeeks)
  expect(items).toHaveLength(8)
  await page.context().close()
})

test('sin red con la app abierta: lo ya visto en solo lectura, sin crear, editar ni borrar', async ({ browser }) => {
  const page = await open(browser, stateOf(ana))
  const context = page.context()
  await page.goto(`/h/${idA}`)
  await expect(page.getByRole('region', { name: 'Calendario' })).toContainText(SWIM)
  await page.getByRole('region', { name: 'Calendario' }).getByRole('link', { name: 'Ver calendario' }).click()
  await expect(page.getByText('Cargando calendario…')).toHaveCount(0)
  // Seen while online: the month, today's detail and the agenda.
  let sheet = await openDetail(page, today, SWIM)
  await expect(sheet).toContainText(PLACE)
  await sheet.getByRole('button', { name: 'Cerrar' }).click()
  await main(page).getByRole('button', { name: 'Agenda', exact: true }).click()
  await expect(main(page).getByRole('list', { name: 'Hoy' })).toContainText(SWIM)
  await main(page).getByRole('button', { name: 'Mes', exact: true }).click()
  await expect(main(page).getByText('Sin conexión · solo lectura')).toHaveCount(0)
  // The copy lives in this user's database for this household.
  const names = await page.evaluate(async () => (await indexedDB.databases()).map((d) => d.name))
  expect(names).toContain(`hub-calendar-${ana.record.id}-${idA}`)

  await context.setOffline(true)
  await expect(main(page).getByText('Sin conexión · solo lectura')).toBeVisible()
  await expect(main(page).getByText(/^Datos de hace /)).toBeVisible()
  await expect(main(page).getByRole('button', { name: 'Nuevo evento' })).toBeDisabled()
  sheet = await openDetail(page, today, SWIM)
  await expect(sheet).toContainText('Sin conexión · solo lectura')
  await expect(sheet.getByRole('button', { name: 'Editar' })).toBeDisabled()
  await expect(sheet.getByRole('button', { name: 'Borrar' })).toBeDisabled()
  await sheet.getByRole('button', { name: 'Cerrar' }).click()
  await main(page).getByRole('button', { name: 'Agenda', exact: true }).click()
  await expect(main(page).getByRole('list', { name: 'Hoy' })).toContainText(SWIM)

  // The panel (moving inside the open app): the widget from the device copy.
  await page.getByRole('navigation', { name: 'Secciones de la casa' }).getByRole('link', { name: 'Panel' }).click()
  const widget = page.getByRole('region', { name: 'Calendario' })
  await expect(widget).toContainText(SWIM)
  await expect(widget).toContainText('Sin conexión · solo lectura')
  await expect(widget.getByRole('button', { name: 'Añadir evento' })).toBeDisabled()

  // Back online: the server again, everything enabled.
  await context.setOffline(false)
  await expect(widget.getByText('Sin conexión · solo lectura')).toHaveCount(0)
  await expect(widget.getByRole('button', { name: 'Añadir evento' })).toBeEnabled()
  await context.close()
})

test('aislamiento: alguien de otra casa no ve ni toca el calendario; con el módulo desactivado no hay pantalla, widget ni API', async ({ browser }) => {
  const events = await serverEvents(ana, idA)
  const swim = events.find((e) => e.title === SWIM)!
  const page = await open(browser, stateOf(eva))
  // Her own household: only her event.
  await openCalendar(page, idB)
  await expect((await pickDay(page, today)).getByRole('listitem')).toHaveCount(1)
  await expect(main(page).getByText(EVA_EVENT)).toBeVisible()
  await expect(page.getByText(SWIM)).toHaveCount(0)

  // Ana's household by URL: back to the selector, nothing of it on screen.
  await page.goto(pagePath(idA))
  await expect(page).toHaveURL(/\/\?switch=true$/)
  await expect(page.getByText(SWIM)).toHaveCount(0)

  // …and through the API with Eva's session.
  const asEva = asSession(api, eva)
  const headers = { Authorization: eva.token }
  expect(await serverEvents(eva, idA)).toEqual([])
  expect((await asEva.get(`/api/collections/calendar_events/records/${swim.id}`)).status()).toBe(404)
  const exceptions = await asEva.get('/api/collections/calendar_exceptions/records', { filter: `household="${idA}"` })
  expect(exceptions.ok()).toBe(true)
  expect(((await exceptions.json()) as { items: unknown[] }).items).toEqual([])
  expect((await asEva.get(`/api/m/calendar/households/${idA}/occurrences`, { from: today, to: addDays(today, 6) })).status()).toBe(403)
  const occurrencePath = (household: string) => `/api/m/calendar/households/${household}/events/${swim.id}/occurrences/${today}`
  expect((await api.delete(occurrencePath(idA), { headers })).status()).toBe(403)
  // Her own household's route does not reach an event of another household.
  expect((await api.delete(occurrencePath(idB), { headers })).status()).toBe(404)
  expect((await api.patch(`/api/collections/calendar_events/records/${swim.id}`, { headers, data: { title: 'Intrusa' } })).status()).toBe(404)
  expect((await api.delete(`/api/collections/calendar_events/records/${swim.id}`, { headers })).status()).toBe(404)
  const intruder = await asEva.post('/api/collections/calendar_events/records', {
    household: idA, title: 'Intrusa', all_day: true, start: today, end: today, repeat: 'none', members: [], color: 'blue', reminder: 'none',
  })
  expect(intruder.status()).toBe(400)
  expect(await serverEvents(ana, idA)).toEqual(events)
  await page.context().close()

  // The module turned off in Ana's household: no page, no widget, no API; the data stays.
  await admin.disableModule(idA, 'calendar')
  const member = await open(browser, stateOf(ana))
  await member.goto(`/h/${idA}`)
  await expect(member.getByText('Aún no hay módulos activos')).toBeVisible()
  await expect(member.getByRole('region', { name: 'Calendario' })).toHaveCount(0)
  await member.goto(pagePath(idA))
  await expect(member.getByRole('heading', { name: 'Este módulo no está activo en esta casa' })).toBeVisible()
  await expect(member.getByText(SWIM)).toHaveCount(0)
  expect((await asSession(api, ana).get(`/api/m/calendar/households/${idA}/occurrences`, { from: today, to: today })).status()).toBe(403)
  expect(await serverEvents(ana, idA)).toEqual([])
  await member.context().close()

  // Back on: the same events.
  await admin.enableModule(idA, 'calendar')
  expect(await serverEvents(ana, idA)).toEqual(events)
})
