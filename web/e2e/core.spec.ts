import { expect, test, type Browser, type BrowserContext, type Page } from '@playwright/test'
import { enterCode, loginByCode } from './support/auth'
import { ADMIN_EMAIL, WEB_URL } from './support/env'
import { nextMessage, seenIds } from './support/mailpit'

// Critical E1 (access, households) and E2 (modules, PWA shell) flows against a
// real server (fresh data dir) + Mailpit, on the production build (service worker).
// Serial and sharing sessions: each login costs an OTP email and the server
// rate-limits requestOTP/authWithOTP per IP, so every person logs in once.
test.describe.configure({ mode: 'serial' })

const run = Date.now().toString(36)
const houseA = `Casa A ${run}`
const houseB = `Casa B ${run}`
const memberEmail = `ana.${run}@example.test`
const ownerEmail = `bea.${run}@example.test`

type State = Awaited<ReturnType<BrowserContext['storageState']>>
let adminState: State
let memberState: State
let ownerState: State
let idA = ''
let idB = ''

async function asUser(browser: Browser, state: State): Promise<Page> {
  const context = await browser.newContext({ storageState: state })
  return context.newPage()
}

const householdId = (page: Page) => /\/h\/([^/?#]+)/.exec(page.url())?.[1] ?? ''

test('camino A: el admin crea una casa, añade a un miembro y este entra con su código', async ({ page, browser }) => {
  await loginByCode(page, ADMIN_EMAIL)
  await expect(page.getByRole('heading', { name: 'Aún no perteneces a ninguna casa' })).toBeVisible()
  await page.getByRole('link', { name: 'Panel de administración' }).click()
  await expect(page.getByRole('heading', { name: 'Administración' })).toBeVisible()

  await page.getByRole('button', { name: 'Nueva casa' }).click()
  await page.getByLabel('Nombre de la casa').fill(houseA)
  await page.getByRole('button', { name: 'Crear casa' }).click()
  await expect(page.getByRole('status').filter({ hasText: `Casa «${houseA}» creada.` })).toBeVisible()

  const seen = await seenIds(page.request, memberEmail)
  const card = page.getByRole('listitem').filter({ has: page.getByRole('heading', { name: houseA }) })
  await card.getByRole('button', { name: `Añadir miembro a ${houseA}` }).click()
  await card.getByLabel('Email').fill(memberEmail)
  await card.getByLabel('Nombre', { exact: true }).fill('Ana')
  await card.getByRole('button', { name: 'Añadir miembro', exact: true }).click()
  await expect(card.getByText('Miembro añadido. Le hemos enviado un correo de bienvenida.')).toBeVisible()
  await expect(card.getByRole('list', { name: `Miembros de ${houseA}` })).toContainText(memberEmail)
  adminState = await page.context().storageState()

  const welcome = await nextMessage(page.request, memberEmail, new RegExp(`Te han añadido a «${houseA}»`), seen)
  expect(welcome).toContain(WEB_URL)

  const member = await (await browser.newContext()).newPage()
  await loginByCode(member, memberEmail)
  // Only one household: "/" enters it directly.
  await expect(member).toHaveURL(/\/h\/[^/]+$/)
  // The household landing is the panel; "La casa" lives in the bottom navigation.
  await expect(member.getByRole('heading', { name: 'Panel', exact: true })).toBeVisible()
  await expect(member.getByRole('banner')).toContainText(houseA)
  idA = householdId(member)
  memberState = await member.context().storageState()
  await member.context().close()
})

test('camino B: con un código del admin, una persona nueva crea su casa y queda como owner', async ({ browser }) => {
  const admin = await asUser(browser, adminState)
  await admin.goto('/admin')
  await admin.getByRole('tab', { name: 'Códigos' }).click()
  await admin.getByRole('button', { name: 'Crear código' }).click()
  const link = await admin.getByRole('textbox', { name: 'Enlace para crear la casa' }).inputValue()
  expect(link).toMatch(new RegExp(`^${WEB_URL}/join#.+`))
  await admin.context().close()

  const page = await (await browser.newContext()).newPage()
  await page.goto(link)
  // The code leaves the address bar as soon as the page reads it.
  await expect(page).toHaveURL(`${WEB_URL}/join`)
  const seen = await seenIds(page.request, ownerEmail)
  await page.getByLabel('Tu email').fill(ownerEmail)
  await page.getByLabel('Tu nombre').fill('Bea')
  await page.getByLabel('Nombre de la casa').fill(houseB)
  await page.getByRole('button', { name: 'Crear mi casa' }).click()
  await expect(page.getByRole('heading', { name: '¡Casa creada!' })).toBeVisible()
  await enterCode(page, ownerEmail, seen)

  await expect(page).toHaveURL(/\/h\/[^/]+$/)
  await expect(page.getByRole('banner')).toContainText(houseB)
  await page.getByRole('navigation', { name: 'Secciones de la casa' }).getByRole('link', { name: 'La casa' }).click()
  await expect(page).toHaveURL(/\/h\/[^/]+\/casa$/)
  await expect(page.getByText('Bea (tú)')).toBeVisible()
  await expect(page.getByText('Gestiona la casa')).toBeVisible()
  await expect(page.getByRole('button', { name: 'Editar datos' })).toBeVisible()
  idB = householdId(page)
  expect(idB).not.toBe(idA)
  ownerState = await page.context().storageState()
  await page.context().close()
})

test('aislamiento: el miembro de A no ve la casa B ni entrando por URL', async ({ browser }) => {
  const page = await asUser(browser, memberState)
  await page.goto('/?switch=true')
  await expect(page.getByRole('heading', { name: 'Elige una casa' })).toBeVisible()
  await expect(page.getByRole('link', { name: houseA })).toBeVisible()
  await expect(page.getByText(houseB)).toHaveCount(0)

  await page.goto(`/h/${idB}`)
  await expect(page).toHaveURL(/\/\?switch=true$/)
  await expect(page.getByRole('heading', { name: 'Elige una casa' })).toBeVisible()
  await expect(page.getByText(houseB)).toHaveCount(0)
  await page.context().close()
})

test('cerrar sesión vuelve al login y las rutas privadas piden entrar', async ({ browser }) => {
  const page = await asUser(browser, memberState)
  // At 375 px the household name fits whole next to the profile menu (#57).
  await page.setViewportSize({ width: 375, height: 740 })
  await page.goto(`/h/${idA}`)
  await expect(page.getByRole('banner')).toContainText(houseA)
  const name = page.getByRole('banner').getByText(houseA)
  expect(await name.evaluate((el) => el.scrollWidth <= el.clientWidth)).toBe(true)
  const menuButton = page.getByRole('button', { name: 'Menú de perfil' })
  await menuButton.click()
  await page.keyboard.press('Escape')
  await expect(page.getByRole('menu')).toHaveCount(0)
  await expect(menuButton).toBeFocused()
  await menuButton.click()
  await page.getByRole('menuitem', { name: 'Cerrar sesión' }).click()
  await expect(page).toHaveURL(/\/login/)
  await expect(page.getByRole('heading', { name: 'Entrar' })).toBeVisible()

  for (const path of [`/h/${idA}`, '/', '/admin']) {
    await page.goto(path)
    await expect(page).toHaveURL(/\/login/)
    await expect(page.getByRole('heading', { name: 'Entrar' })).toBeVisible()
  }
  await page.context().close()
})

// ── E2: modules per household and the installable shell ──────────────────────

const noteB = `Nota de la casa B ${run}`
const sections = (page: Page) => page.getByRole('navigation', { name: 'Secciones de la casa' })
const widget = (page: Page, name: string) => page.getByRole('region', { name })
const SERVER_PATH = /^\/(api|_)(\/|$)/

/** Board notes of a household and a create attempt, straight against the API with the page's session. */
async function boardApi(page: Page, household: string) {
  return page.evaluate(async (household) => {
    const { token, record } = JSON.parse(localStorage.getItem('pocketbase_auth') ?? '{}') as { token: string; record: { id: string } }
    const headers = { Authorization: token, 'Content-Type': 'application/json' }
    const filter = encodeURIComponent(`household="${household}"`)
    const list = await fetch(`/api/collections/board_notes/records?filter=${filter}`, { headers })
    const create = await fetch('/api/collections/board_notes/records', {
      method: 'POST',
      headers,
      body: JSON.stringify({ household, author: record.id, text: 'Intento', color: 'yellow' }),
    })
    return { listStatus: list.status, total: ((await list.json()) as { totalItems: number }).totalItems, createStatus: create.status }
  }, household)
}

/** "<cache name> <path>" of every entry in Cache Storage. */
function cachedEntries(page: Page) {
  return page.evaluate(async () => {
    const entries: string[] = []
    for (const name of await caches.keys()) {
      for (const req of await (await caches.open(name)).keys()) entries.push(`${name} ${new URL(req.url).pathname}`)
    }
    return entries
  })
}

const serverEntries = (entries: string[]) => entries.filter((e) => SERVER_PATH.test(e.split(' ')[1] ?? ''))

test.describe('E2: módulos y PWA', () => {
  // The server allows 30 /api/hub requests per minute and IP (server/internal/core/migrations_auth.go)
  // and the flows above spend most of it: start these on a fresh window instead of hitting a 429.
  test.beforeAll(async () => {
    test.setTimeout(90_000)
    await new Promise((resolve) => setTimeout(resolve, 61_000))
  })

  test('módulos: el owner activa el Tablón, aparece en navegación y panel, y un miembro lo ve', async ({ browser }) => {
    const owner = await asUser(browser, ownerState)
    await owner.goto(`/h/${idB}/casa`)
    // Ana (member of A) joins B too: she will switch between both households.
    const add = owner.getByRole('form', { name: 'Añadir a alguien' })
    await add.getByLabel('Email').fill(memberEmail)
    await add.getByLabel('Nombre', { exact: true }).fill('Ana')
    await add.getByRole('button', { name: 'Añadir miembro' }).click()
    await expect(add.getByRole('status')).toHaveText('Miembro añadido. Le hemos enviado un correo de bienvenida.')
    await expect(owner.getByRole('button', { name: 'Quitar a Ana' })).toBeVisible()

    await expect(sections(owner).getByRole('link', { name: 'Tablón' })).toHaveCount(0)
    await owner.getByRole('button', { name: 'Activar Tablón' }).click()
    await owner.getByRole('button', { name: 'Sí, activar' }).click()
    await expect(owner.getByRole('status').filter({ hasText: 'Tablón activado.' })).toBeVisible()
    await expect(sections(owner).getByRole('link', { name: 'Tablón' })).toBeVisible()

    await sections(owner).getByRole('link', { name: 'Tablón' }).click()
    await expect(owner.getByRole('heading', { name: 'Tablón', level: 1 })).toBeVisible()
    await owner.getByRole('button', { name: 'Nueva nota' }).click()
    await owner.getByLabel('Texto de la nota').fill(noteB)
    await owner.getByRole('button', { name: 'Publicar' }).click()
    await expect(owner.getByText(noteB)).toBeVisible()
    await sections(owner).getByRole('link', { name: 'Panel' }).click()
    await expect(widget(owner, 'Tablón')).toContainText(noteB)
    await owner.context().close()

    const member = await asUser(browser, memberState)
    await member.goto(`/h/${idB}`)
    await expect(member.getByRole('banner')).toContainText(houseB)
    await expect(sections(member).getByRole('link', { name: 'Tablón' })).toBeVisible()
    await expect(widget(member, 'Tablón')).toContainText(noteB)
    await member.context().close()
  })

  test('cambio de casa: el miembro pasa de B a A y no ve nada de B', async ({ browser }) => {
    const page = await asUser(browser, memberState)
    await page.goto(`/h/${idB}`)
    await expect(widget(page, 'Tablón')).toContainText(noteB)

    await page.getByRole('link', { name: 'Cambiar de casa' }).click()
    await page.getByRole('link', { name: houseA }).click()
    await expect(page).toHaveURL(new RegExp(`/h/${idA}$`))
    await expect(page.getByRole('banner')).toContainText(houseA)
    await expect(page.getByText('Aún no hay módulos activos')).toBeVisible()
    await expect(sections(page).getByRole('link', { name: 'Tablón' })).toHaveCount(0)
    await expect(page.getByText(noteB)).toHaveCount(0)
    await expect(page.getByText(houseB)).toHaveCount(0)

    // Not active in A: its page is blocked.
    await page.goto(`/h/${idA}/board`)
    await expect(page.getByRole('heading', { name: 'Este módulo no está activo en esta casa' })).toBeVisible()
    await page.context().close()
  })

  test('módulos: el owner desactiva el Tablón y desaparece; su ruta y su API quedan bloqueadas', async ({ browser }) => {
    const owner = await asUser(browser, ownerState)
    await owner.goto(`/h/${idB}/casa`)
    await owner.getByRole('button', { name: 'Desactivar Tablón' }).click()
    await owner.getByRole('button', { name: 'Sí, desactivar' }).click()
    await expect(owner.getByRole('status').filter({ hasText: 'Tablón desactivado.' })).toBeVisible()
    await expect(sections(owner).getByRole('link', { name: 'Tablón' })).toHaveCount(0)
    await owner.context().close()

    const member = await asUser(browser, memberState)
    await member.goto(`/h/${idB}`)
    await expect(member.getByRole('banner')).toContainText(houseB)
    await expect(member.getByText('Aún no hay módulos activos')).toBeVisible()
    await expect(sections(member).getByRole('link', { name: 'Tablón' })).toHaveCount(0)
    await expect(member.getByText(noteB)).toHaveCount(0)

    await member.goto(`/h/${idB}/board`)
    await expect(member.getByRole('heading', { name: 'Este módulo no está activo en esta casa' })).toBeVisible()
    await expect(member.getByText(noteB)).toHaveCount(0)
    // The generic records API does not go through the shell: its rules hide and reject it too (D3).
    const api = await boardApi(member, idB)
    expect(api).toMatchObject({ listStatus: 200, total: 0 })
    expect(api.createStatus).toBeGreaterThanOrEqual(400)
    expect(api.createStatus).toBeLessThan(500)
    await member.context().close()
  })

  test('PWA: manifest y service worker; el shell abre sin conexión y nada de la casa queda tras cerrar sesión', async ({ browser }) => {
    const context = await browser.newContext({ storageState: memberState })
    const page = await context.newPage()
    const servedBySw: string[] = []
    page.on('response', (r) => {
      if (SERVER_PATH.test(new URL(r.url()).pathname) && r.fromServiceWorker()) servedBySw.push(r.url())
    })

    await page.goto(`/h/${idB}`)
    await expect(page.getByRole('banner')).toContainText(houseB)
    const href = await page.locator('link[rel="manifest"]').getAttribute('href')
    const manifest = (await (await page.request.get(href!)).json()) as Record<string, unknown>
    expect(manifest).toMatchObject({ name: 'Hub Familiar', display: 'standalone', start_url: '/' })
    expect(await page.evaluate(async () => (await navigator.serviceWorker.ready).scope)).toBe(`${WEB_URL}/`)

    // Only the app shell is cached: never an /api or /_ response.
    const cached = await cachedEntries(page)
    expect(cached.some((e) => e.endsWith(' /index.html'))).toBe(true)
    expect(serverEntries(cached)).toEqual([])

    await context.setOffline(true)
    await page.reload()
    await expect(page.getByRole('status', { name: 'Sin conexión' })).toBeVisible()
    await expect(page.getByRole('alert')).toContainText('Sin conexión')
    await expect(page.getByRole('button', { name: 'Reintentar' })).toBeVisible()
    await expect(page.getByText(houseB)).toHaveCount(0)
    // Deep links also open offline (navigation fallback to the cached shell).
    await page.goto(`/h/${idB}/casa`)
    await expect(page.getByRole('button', { name: 'Reintentar' })).toBeVisible()

    await context.setOffline(false)
    await expect(page.getByRole('status', { name: 'Sin conexión' })).toHaveCount(0)
    await page.getByRole('button', { name: 'Reintentar' }).click()
    await expect(page.getByRole('banner')).toContainText(houseB)

    await page.getByRole('button', { name: 'Menú de perfil' }).click()
    await page.getByRole('menuitem', { name: 'Cerrar sesión' }).click()
    await expect(page).toHaveURL(/\/login/)
    const left = await page.evaluate(async () => ({
      storage: Object.keys(localStorage),
      caches: await caches.keys(),
      databases: (await indexedDB.databases()).map((d) => d.name),
    }))
    expect(left.storage.filter((k) => k.startsWith('pocketbase') || k === 'hub.lastHousehold')).toEqual([])
    expect(left.caches.every((name) => name.startsWith('workbox-precache'))).toBe(true)
    expect(left.databases).toEqual([])
    expect(serverEntries(await cachedEntries(page))).toEqual([])

    await context.setOffline(true)
    await page.goto(`/h/${idB}`)
    await expect(page).toHaveURL(/\/login/)
    await expect(page.getByRole('heading', { name: 'Entrar' })).toBeVisible()
    await expect(page.getByText(houseB)).toHaveCount(0)
    expect(servedBySw).toEqual([])
    await context.close()
  })
})
