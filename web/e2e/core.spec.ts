import { expect, test, type Browser, type BrowserContext, type Page } from '@playwright/test'
import { enterCode, loginByCode } from './support/auth'
import { ADMIN_EMAIL, WEB_URL } from './support/env'
import { nextMessage, seenIds } from './support/mailpit'

// Critical E1 flows against a real server (fresh data dir) + Mailpit.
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
  await page.goto(`/h/${idA}`)
  await expect(page.getByRole('banner')).toContainText(houseA)
  await page.getByRole('button', { name: 'Cerrar sesión' }).click()
  await expect(page).toHaveURL(/\/login/)
  await expect(page.getByRole('heading', { name: 'Entrar' })).toBeVisible()

  for (const path of [`/h/${idA}`, '/', '/admin']) {
    await page.goto(path)
    await expect(page).toHaveURL(/\/login/)
    await expect(page.getByRole('heading', { name: 'Entrar' })).toBeVisible()
  }
  await page.context().close()
})
