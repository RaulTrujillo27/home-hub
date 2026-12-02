import { expect, test, type APIRequestContext, type Browser, type Locator, type Page } from '@playwright/test'
import { ADMIN_EMAIL, WEB_URL } from './support/env'
import { apiLogin, asSession, stateOf, type Session, type State } from './support/seed'

// E5 Tareas de la casa (#99, and #152 for undated tasks of several people) against the real server + the production build, at
// 375 px: two members share a task by turns (deterministic turn, undo, skip,
// postpone, history), the panel widget, and isolation from another household
// and with the module turned off.
// Serial and sharing sessions: the server limits login codes per IP.
test.describe.configure({ mode: 'serial' })

const run = Date.now().toString(36)
const anaEmail = `ana.tareas.${run}@example.test`
const betoEmail = `beto.tareas.${run}@example.test`
const evaEmail = `eva.tareas.${run}@example.test`
const MOBILE = { width: 375, height: 740 }
const TIME_ZONE = 'Europe/Madrid'
const TRASH = 'Sacar la basura'
const LAUNDRY = 'Poner la lavadora'
const PLANTS = 'Regar las plantas'
const EVA_TASK = `Tarea de Eva ${run}`

/** "YYYY-MM-DD" of an instant in the households' zone. */
const dayIn = (ms: number) => new Intl.DateTimeFormat('en-CA', { timeZone: TIME_ZONE }).format(new Date(ms))
const addDays = (day: string, n: number) => new Date(Date.parse(`${day}T12:00:00Z`) + n * 86_400_000).toISOString().slice(0, 10)
/** Local day of a stored `due_on` ("2026-11-30 11:00:00.000Z"). */
const dayOf = (utc: string) => dayIn(Date.parse(utc.replace(' ', 'T')))

let api: APIRequestContext
let admin: ReturnType<typeof asSession>
let ana: Session
let beto: Session
let eva: Session
let idA = ''
let idB = ''

type ServerTask = {
  id: string; title: string; repeat: string; due_on: string; done: boolean; assign_mode: string; rotation: string[]; turn: string; assignee: string
  assignees: string[]
}
type ServerMark = { id: string; task: string; kind: string; done_by: string; due_to: string; due_to_people: string[]; due_on: string }
type AgendaItem = { task: string; title: string; day: string; assignee: string; pending: boolean }
type Agenda = { today: string; items: AgendaItem[] }

async function serverTasks(session: Session, household: string): Promise<ServerTask[]> {
  const res = await asSession(api, session).get('/api/collections/chores_tasks/records', { filter: `household="${household}"`, perPage: '200', sort: 'title' })
  expect(res.ok()).toBe(true)
  return ((await res.json()) as { items: ServerTask[] }).items
}

async function serverTask(session: Session, title: string): Promise<ServerTask> {
  const t = (await serverTasks(session, idA)).find((x) => x.title === title)
  expect(t, `tarea «${title}»`).toBeTruthy()
  return t!
}

async function serverMarks(session: Session, household: string): Promise<ServerMark[]> {
  const res = await asSession(api, session).get('/api/collections/chores_completions/records', {
    filter: `household="${household}"`,
    perPage: '200',
    sort: '-done_at',
  })
  expect(res.ok()).toBe(true)
  return ((await res.json()) as { items: ServerMark[] }).items
}

async function serverAgenda(session: Session, household: string): Promise<Agenda> {
  const res = await asSession(api, session).get(`/api/m/chores/households/${household}/agenda`)
  expect(res.ok()).toBe(true)
  return (await res.json()) as Agenda
}

/** Who each vez of a task falls to in this week's agenda, by day. */
async function turns(session: Session, taskId: string): Promise<Record<string, string>> {
  const items = (await serverAgenda(session, idA)).items.filter((i) => i.task === taskId)
  return Object.fromEntries(items.map((i) => [i.day, i.assignee]))
}

/** Creates a task through the records API (what the form sends), first vez today. */
async function createTask(session: Session, household: string, body: Record<string, unknown>): Promise<string> {
  const res = await asSession(api, session).post('/api/collections/chores_tasks/records', {
    household, icon: '', repeat: 'every_days', interval_days: 7, weekdays: [], month_day: 0, assign_mode: 'anyone', ...body,
  })
  expect(res.ok(), `crear tarea: HTTP ${res.status()}`).toBe(true)
  return ((await res.json()) as { id: string }).id
}

async function open(browser: Browser, state: State): Promise<Page> {
  const context = await browser.newContext({ storageState: state, viewport: MOBILE })
  return context.newPage()
}

const pagePath = (household: string) => `/h/${household}/chores`
const view = (page: Page, name: 'Hoy' | 'Semana' | 'Por persona' | 'Todas las tareas' | 'Historial') =>
  page.getByRole('main').getByRole('button', { name, exact: true }).click()
const todayList = (page: Page) => page.getByRole('main').getByRole('list', { name: 'Tareas de hoy' })
const row = (scope: Locator, title: string) => scope.getByRole('listitem').filter({ hasText: title })
const notice = (page: Page, text: string) => expect(page.getByRole('status').filter({ hasText: text })).toBeAttached()

async function openChores(page: Page, household = idA) {
  await page.goto(pagePath(household))
  await expect(page.getByRole('heading', { name: 'Tareas', level: 1 })).toBeVisible()
  await expect(page.getByText('Cargando tareas…')).toHaveCount(0)
}

test.beforeAll(async ({ playwright }) => {
  // Waiting for the server's code limits may take up to a few minutes when other spec files ran first.
  test.setTimeout(420_000)
  api = await playwright.request.newContext({ baseURL: WEB_URL })
  admin = asSession(api, await apiLogin(api, ADMIN_EMAIL))
  idA = await admin.createHousehold(`Casa Tareas ${run}`)
  await admin.addMember(idA, anaEmail, 'Ana')
  await admin.addMember(idA, betoEmail, 'Beto')
  await admin.enableModule(idA, 'chores')
  // Someone of another household, with a task of her own.
  idB = await admin.createHousehold(`Casa Ajena ${run}`)
  await admin.addMember(idB, evaEmail, 'Eva')
  await admin.enableModule(idB, 'chores')
  ana = await apiLogin(api, anaEmail)
  beto = await apiLogin(api, betoEmail)
  eva = await apiLogin(api, evaEmail)
  await createTask(eva, idB, { title: EVA_TASK })
})

test.afterAll(async () => {
  await api?.dispose()
})

test('A crea una tarea por turnos entre B y A, empezando por B', async ({ browser }) => {
  const page = await open(browser, stateOf(ana))
  await openChores(page)
  await expect(page.getByRole('heading', { name: 'Aún no hay tareas' })).toBeVisible()
  await page.getByRole('button', { name: 'Nueva tarea' }).click()
  const sheet = page.getByRole('dialog', { name: 'Nueva tarea' })
  await expect(sheet.getByLabel('Título')).toBeFocused()
  await sheet.getByLabel('Título').fill(TRASH)
  await sheet.getByLabel('Icono (opcional)').fill('🗑️')
  await expect(sheet.getByLabel('Se repite')).toHaveValue('every_days')
  await sheet.getByLabel('Cada cuántos días').fill('1')
  await expect(sheet.getByLabel('Primera vez')).toHaveValue(dayIn(Date.now()))
  await sheet.getByText('Por turnos', { exact: true }).click()
  // Both take part; Beto goes first.
  const order = sheet.getByRole('list', { name: 'Orden de los turnos' })
  await expect(order.getByRole('checkbox')).toHaveCount(2)
  const up = sheet.getByRole('button', { name: 'Subir a Beto' })
  if (await up.isEnabled()) await up.click()
  await expect(order.getByRole('listitem').first()).toContainText('Beto')
  await sheet.getByRole('button', { name: 'Guardar', exact: true }).click()
  await expect(sheet).toHaveCount(0)
  await notice(page, 'Tarea creada.')

  await expect(row(todayList(page), TRASH)).toContainText('Le toca a Beto')
  const t = await serverTask(ana, TRASH)
  expect(t).toMatchObject({ assign_mode: 'rotation', rotation: [beto.record.id, ana.record.id], turn: beto.record.id })
  expect(dayOf(t.due_on)).toBe(dayIn(Date.now()))
  await page.context().close()
})

test('B la ve en «Hoy», la marca y el turno pasa a A; sale en el historial; deshacer la devuelve; saltar mantiene a B', async ({ browser }) => {
  const today = dayIn(Date.now())
  const tomorrow = addDays(today, 1)
  const t = await serverTask(beto, TRASH)
  const page = await open(browser, stateOf(beto))
  await openChores(page)
  const mine = row(todayList(page), TRASH)
  await expect(mine).toContainText('Te toca a ti')

  // Hecho: the next vez is tomorrow and falls to Ana, then Beto again (deterministic).
  await mine.getByRole('button', { name: `Hecho: ${TRASH}` }).click()
  await notice(page, `«${TRASH}» hecha.`)
  await expect(page.getByRole('heading', { name: 'No hay tareas para hoy' })).toBeVisible()
  await view(page, 'Semana')
  await expect(row(page.getByRole('region', { name: 'Mañana' }), TRASH)).toContainText('Le toca a Ana')
  let after = await serverTask(beto, TRASH)
  expect(after.turn).toBe(ana.record.id)
  expect(dayOf(after.due_on)).toBe(tomorrow)
  const projected = await turns(beto, t.id)
  expect(projected[tomorrow]).toBe(ana.record.id)
  expect(projected[addDays(today, 2)]).toBe(beto.record.id)
  expect(projected[addDays(today, 3)]).toBe(ana.record.id)

  // In the history: who did it and whose turn it was.
  await view(page, 'Historial')
  const history = page.getByRole('list', { name: /^Historial de / })
  await expect(row(history, TRASH)).toContainText('Hecha por Beto · le tocaba a Beto')
  const marks = await serverMarks(beto, idA)
  expect(marks).toMatchObject([{ task: t.id, kind: 'done', done_by: beto.record.id, due_to: beto.record.id }])

  // Deshacer (the last mark): back to today and Beto's turn, gone from the history.
  await row(history, TRASH).getByRole('button', { name: `Deshacer: ${TRASH}` }).click()
  await notice(page, `Deshecho: «${TRASH}» vuelve a estar pendiente.`)
  await expect(page.getByRole('heading', { name: /^Nada anotado en / })).toBeVisible()
  after = await serverTask(beto, TRASH)
  expect(after.turn).toBe(beto.record.id)
  expect(dayOf(after.due_on)).toBe(today)
  expect(await serverMarks(beto, idA)).toEqual([])
  await view(page, 'Hoy')
  await expect(row(todayList(page), TRASH)).toContainText('Te toca a ti')

  // Saltar: counts for this vez, the next one is still Beto's.
  await row(todayList(page), TRASH).getByRole('button', { name: `Más opciones: ${TRASH}` }).click()
  const menu = page.getByRole('dialog', { name: TRASH })
  await menu.getByRole('button', { name: 'Saltar esta vez' }).click()
  await expect(menu).toHaveCount(0)
  await notice(page, `«${TRASH}» saltada esta vez.`)
  await view(page, 'Semana')
  await expect(row(page.getByRole('region', { name: 'Mañana' }), TRASH)).toContainText('Te toca a ti')
  after = await serverTask(beto, TRASH)
  expect(after.turn).toBe(beto.record.id)
  expect(dayOf(after.due_on)).toBe(tomorrow)
  expect((await turns(beto, t.id))[tomorrow]).toBe(beto.record.id)
  expect(await serverMarks(beto, idA)).toMatchObject([{ task: t.id, kind: 'skipped', done_by: beto.record.id, due_to: beto.record.id }])
  await view(page, 'Historial')
  await expect(row(page.getByRole('list', { name: /^Historial de / }), TRASH)).toContainText('Saltada por Beto · le tocaba a Beto')
  await page.context().close()
})

test('posponer mueve la vez a mañana sin anotarla en el historial', async ({ browser }) => {
  const today = dayIn(Date.now())
  const id = await createTask(ana, idA, { title: LAUNDRY, icon: '🧺', assign_mode: 'fixed', assignee: ana.record.id })
  const marksBefore = (await serverMarks(ana, idA)).length
  const page = await open(browser, stateOf(ana))
  await openChores(page)
  const laundry = row(todayList(page), LAUNDRY)
  await expect(laundry).toContainText('Te toca a ti')
  await laundry.getByRole('button', { name: `Más opciones: ${LAUNDRY}` }).click()
  const menu = page.getByRole('dialog', { name: LAUNDRY })
  await expect(menu).toContainText('Toca hoy')
  await menu.getByRole('button', { name: 'Posponer a mañana' }).click()
  await expect(menu).toHaveCount(0)
  await notice(page, `«${LAUNDRY}» pospuesta a mañana.`)
  await expect(row(todayList(page), LAUNDRY)).toHaveCount(0)
  await view(page, 'Semana')
  await expect(row(page.getByRole('region', { name: 'Mañana' }), LAUNDRY)).toContainText('Te toca a ti')

  expect(dayOf((await serverTask(ana, LAUNDRY)).due_on)).toBe(addDays(today, 1))
  expect((await turns(ana, id))[addDays(today, 1)]).toBe(ana.record.id)
  expect(await serverMarks(ana, idA)).toHaveLength(marksBefore)
  await page.context().close()
})

test('panel: el widget muestra las de hoy y permite «Hecho»', async ({ browser }) => {
  const id = await createTask(ana, idA, { title: PLANTS, icon: '🪴', interval_days: 3 })
  const page = await open(browser, stateOf(ana))
  await page.goto(`/h/${idA}`)
  const widget = page.getByRole('region', { name: 'Tareas' })
  // The trash and the laundry are tomorrow's now: only the plants today.
  await expect(widget).toContainText('Queda 1 para hoy.')
  const plants = row(widget.getByRole('list', { name: 'Tareas de hoy' }), PLANTS)
  await expect(plants).toContainText('Cualquiera')
  await expect(widget.getByText(TRASH)).toHaveCount(0)

  await plants.getByRole('button', { name: `Hecho: ${PLANTS}` }).click()
  await expect(widget.getByRole('status').filter({ hasText: `«${PLANTS}» hecha.` })).toBeAttached()
  await expect(widget).toContainText('Nada pendiente hoy.')
  expect((await serverMarks(ana, idA))[0]).toMatchObject({ task: id, kind: 'done', done_by: ana.record.id, due_to: '' })

  await widget.getByRole('link', { name: 'Ver tareas' }).click()
  await expect(page).toHaveURL(new RegExp(`${pagePath(idA)}$`))
  await view(page, 'Historial')
  await expect(row(page.getByRole('list', { name: /^Historial de / }), PLANTS)).toContainText('Hecha por Ana · para cualquiera')
  await page.context().close()
})

test('aislamiento: alguien de otra casa no ve ni abre las tareas; con el módulo desactivado no hay pantalla, widget ni API', async ({ browser }) => {
  const tasks = await serverTasks(ana, idA)
  const marks = await serverMarks(ana, idA)
  expect(tasks).toHaveLength(3)
  const page = await open(browser, stateOf(eva))
  // Her own household: only her task.
  await openChores(page, idB)
  await expect(row(todayList(page), EVA_TASK)).toBeVisible()
  await expect(todayList(page).getByRole('listitem')).toHaveCount(1)
  for (const t of tasks) await expect(page.getByText(t.title, { exact: true })).toHaveCount(0)

  // Ana's household by URL: back to the selector, nothing of it on screen.
  await page.goto(pagePath(idA))
  await expect(page).toHaveURL(/\/\?switch=true$/)
  for (const t of tasks) await expect(page.getByText(t.title, { exact: true })).toHaveCount(0)

  // …and through the API with Eva's session.
  const asEva = asSession(api, eva)
  const headers = { Authorization: eva.token }
  const trash = tasks.find((t) => t.title === TRASH)!
  expect(await serverTasks(eva, idA)).toEqual([])
  expect(await serverMarks(eva, idA)).toEqual([])
  expect((await asEva.get(`/api/collections/chores_tasks/records/${trash.id}`)).status()).toBe(404)
  expect((await asEva.get(`/api/collections/chores_completions/records/${marks[0]!.id}`)).status()).toBe(404)
  expect((await asEva.get(`/api/m/chores/households/${idA}/agenda`)).status()).toBe(403)
  expect((await asEva.post(`/api/m/chores/households/${idA}/tasks/${trash.id}/done`, { due_on: dayOf(trash.due_on) })).status()).toBe(403)
  // Her own household's route does not reach a task of another household.
  expect((await asEva.post(`/api/m/chores/households/${idB}/tasks/${trash.id}/done`, { due_on: dayOf(trash.due_on) })).status()).toBe(404)
  expect((await api.patch(`/api/collections/chores_tasks/records/${trash.id}`, { headers, data: { title: 'Intrusa' } })).status()).toBe(404)
  expect((await api.delete(`/api/collections/chores_tasks/records/${trash.id}`, { headers })).status()).toBe(404)
  const intruder = await asEva.post('/api/collections/chores_tasks/records', {
    household: idA, title: 'Intrusa', repeat: 'every_days', interval_days: 1, assign_mode: 'anyone',
  })
  expect(intruder.status()).toBe(400)
  expect(await serverTasks(ana, idA)).toEqual(tasks)
  await page.context().close()

  // The module turned off in Ana's household: no page, no widget, no API; the data stays.
  await admin.disableModule(idA, 'chores')
  const member = await open(browser, stateOf(ana))
  await member.goto(`/h/${idA}`)
  await expect(member.getByText('Aún no hay módulos activos')).toBeVisible()
  await expect(member.getByRole('region', { name: 'Tareas' })).toHaveCount(0)
  await member.goto(pagePath(idA))
  await expect(member.getByRole('heading', { name: 'Este módulo no está activo en esta casa' })).toBeVisible()
  for (const t of tasks) await expect(member.getByText(t.title, { exact: true })).toHaveCount(0)
  expect((await asSession(api, ana).get(`/api/m/chores/households/${idA}/agenda`)).status()).toBe(403)
  expect(await serverTasks(ana, idA)).toEqual([])
  expect(await serverMarks(ana, idA)).toEqual([])
  await member.context().close()

  // Back on: the same tasks and history.
  await admin.enableModule(idA, 'chores')
  expect(await serverTasks(ana, idA)).toEqual(tasks)
  expect((await serverMarks(ana, idA)).map((m) => m.id)).toEqual(marks.map((m) => m.id))
})

test('#150: A crea una tarea sin fecha para A y B; B la marca, sale del historial al deshacer y vuelve; la otra casa no la ve', async ({ browser }) => {
  const PAINT = `Pintar los radiadores ${run}`
  const page = await open(browser, stateOf(ana))
  await openChores(page)
  await page.getByRole('button', { name: 'Nueva tarea' }).click()
  const sheet = page.getByRole('dialog', { name: 'Nueva tarea' })
  await sheet.getByLabel('Título').fill(PAINT)
  await sheet.getByLabel('Se repite').selectOption('once')
  // No first day and no turns for an undated task (#150 D1).
  await expect(sheet.getByLabel('Primera vez')).toHaveCount(0)
  await expect(sheet.getByText('Por turnos', { exact: true })).toHaveCount(0)
  await sheet.getByText('Personas concretas', { exact: true }).click()
  const people = sheet.getByRole('group', { name: 'Personas' })
  await expect(people.getByRole('checkbox', { name: 'Ana' })).toBeChecked()
  await people.getByRole('checkbox', { name: 'Beto' }).check()
  await sheet.getByRole('button', { name: 'Guardar', exact: true }).click()
  await expect(sheet).toHaveCount(0)
  await notice(page, 'Tarea creada.')
  const undatedBlock = (p: Page) => p.getByRole('main').getByRole('region', { name: 'Sin fecha' })
  await expect(row(undatedBlock(page), PAINT)).toContainText('Te toca a ti y a Beto')
  const t = await serverTask(ana, PAINT)
  expect(t).toMatchObject({ repeat: 'once', due_on: '', done: false, assign_mode: 'fixed', assignees: [ana.record.id, beto.record.id] })
  await page.context().close()

  // B sees it as hers too, and marks it: done for both, out of the lists.
  const other = await open(browser, stateOf(beto))
  await openChores(other)
  const paint = row(undatedBlock(other), PAINT)
  await expect(paint).toContainText('Te toca a ti y a Ana')
  await expect(paint.getByRole('button', { name: /Más opciones/ })).toHaveCount(0)
  await view(other, 'Semana')
  await expect(other.getByText(PAINT, { exact: true })).toHaveCount(0)
  await view(other, 'Hoy')
  await row(undatedBlock(other), PAINT).getByRole('button', { name: `Hecho: ${PAINT}` }).click()
  await notice(other, `«${PAINT}» hecha.`)
  await expect(other.getByRole('main').getByText(PAINT, { exact: true })).toHaveCount(0)
  expect(await serverTask(beto, PAINT)).toMatchObject({ done: true, due_on: '' })
  expect((await serverMarks(beto, idA))[0]).toMatchObject({
    task: t.id, kind: 'done', done_by: beto.record.id, due_to_people: [ana.record.id, beto.record.id], due_on: '',
  })
  await view(other, 'Todas las tareas')
  await expect(other.getByRole('list', { name: 'Todas las tareas' })).toBeVisible()
  await expect(other.getByText(PAINT, { exact: true })).toHaveCount(0)

  // History: done by B for both; Deshacer brings it back to pending.
  await view(other, 'Historial')
  const history = other.getByRole('list', { name: /^Historial de / })
  await expect(row(history, PAINT)).toContainText('Hecha por Beto · les tocaba a Ana y Beto')
  await row(history, PAINT).getByRole('button', { name: `Deshacer: ${PAINT}` }).click()
  await notice(other, `Deshecho: «${PAINT}» vuelve a estar pendiente.`)
  await expect(row(history, PAINT)).toHaveCount(0)
  expect(await serverTask(beto, PAINT)).toMatchObject({ done: false })
  await view(other, 'Hoy')
  await expect(row(undatedBlock(other), PAINT)).toContainText('Te toca a ti y a Ana')
  // The panel widget shows it apart from today's.
  await other.goto(`/h/${idA}`)
  await expect(other.getByRole('region', { name: 'Tareas' })).toContainText(`sin fecha: ${PAINT}`)
  await other.context().close()

  // Someone of another household: nothing of it, by screen or API.
  const asEva = asSession(api, eva)
  expect((await asEva.get(`/api/collections/chores_tasks/records/${t.id}`)).status()).toBe(404)
  expect((await asEva.get(`/api/m/chores/households/${idA}/agenda`)).status()).toBe(403)
  expect((await asEva.post(`/api/m/chores/households/${idA}/tasks/${t.id}/done`, {})).status()).toBe(403)
  expect((await asEva.post(`/api/m/chores/households/${idB}/tasks/${t.id}/done`, {})).status()).toBe(404)
  const evaAgenda = (await (await asEva.get(`/api/m/chores/households/${idB}/agenda`)).json()) as { undated?: { title: string }[] }
  expect((evaAgenda.undated ?? []).map((u) => u.title)).not.toContain(PAINT)
  expect(await serverTask(ana, PAINT)).toMatchObject({ done: false })
})
