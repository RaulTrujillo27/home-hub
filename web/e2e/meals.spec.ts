import { expect, test, type APIRequestContext, type Browser, type Page } from '@playwright/test'
import { ADMIN_EMAIL, WEB_URL } from './support/env'
import { apiLogin, asSession, stateOf, type Session, type State } from './support/seed'

// E7 Menú y recetas (#113) against the real server + the production build, at
// 375 px: recipe book (tags, search), the weekly menu (recipe and free text),
// copy of the previous week, menu -> shopping list without duplicates, a recipe
// deleted while in the menu (D14), the panel widget, and isolation from
// another household and with the module turned off.
// Serial and sharing sessions: the server limits login codes per IP.
test.describe.configure({ mode: 'serial' })

const run = Date.now().toString(36)
const anaEmail = `ana.menu.${run}@example.test`
const betoEmail = `beto.menu.${run}@example.test`
const evaEmail = `eva.menu.${run}@example.test`
const MOBILE = { width: 375, height: 740 }
const TIME_ZONE = 'Europe/Madrid'
const LENTILS = 'Lentejas con chorizo'
const SALAD = 'Ensalada de pasta'
const OMELETTE = 'Tortilla de patata'
const EVA_RECIPE = `Receta de Eva ${run}`
const SOURCE = 'https://example.test/lentejas'

/** "YYYY-MM-DD" of an instant in the households' zone. */
const dayIn = (ms: number) => new Intl.DateTimeFormat('en-CA', { timeZone: TIME_ZONE }).format(new Date(ms))
const addDays = (day: string, n: number) => new Date(Date.parse(`${day}T12:00:00Z`) + n * 86_400_000).toISOString().slice(0, 10)
const mondayOf = (day: string) => addDays(day, -((new Date(`${day}T12:00:00Z`).getUTCDay() + 6) % 7))
const today = dayIn(Date.now())
const monday = mondayOf(today)
/** A day of the previous week that is not today's weekday, so copying it fills a free slot. */
const copyFrom = addDays(monday, today === addDays(monday, 1) ? -5 : -6)
const copyTo = addDays(copyFrom, 7)
const WEEKDAY = (day: string) => new Intl.DateTimeFormat('es-ES', { weekday: 'long', timeZone: 'UTC' }).format(new Date(`${day}T12:00:00Z`))

let api: APIRequestContext
let admin: ReturnType<typeof asSession>
let ana: Session
let beto: Session
let eva: Session
let idA = ''
let idB = ''

type ServerRecipe = { id: string; title: string; tags: string[]; source_url: string; servings: number; ingredients: { text: string; name: string }[] }
type ServerDish = { id: string; day: string; slot: string; recipe: string; text: string; servings: number }
type ServerItem = { id: string; name: string; checked: boolean; source: string }

const records = async <T>(session: Session, collection: string, household: string): Promise<T[]> => {
  const res = await asSession(api, session).get(`/api/collections/${collection}/records`, { filter: `household="${household}"`, perPage: '200', sort: 'id' })
  expect(res.ok()).toBe(true)
  return ((await res.json()) as { items: T[] }).items
}
const serverRecipes = (s: Session, h = idA) => records<ServerRecipe>(s, 'meals_recipes', h)
const serverDishes = (s: Session, h = idA) => records<ServerDish>(s, 'meals_menu_entries', h)
const serverItems = (s: Session, h = idA) => records<ServerItem>(s, 'shopping_items', h)

async function recipeId(session: Session, title: string): Promise<string> {
  const r = (await serverRecipes(session)).find((x) => x.title === title)
  expect(r, `receta «${title}»`).toBeTruthy()
  return r!.id
}

async function open(browser: Browser, state: State): Promise<Page> {
  const context = await browser.newContext({ storageState: state, viewport: MOBILE })
  return context.newPage()
}

const menuPath = (h: string) => `/h/${h}/meals`
const recipesPath = (h: string) => `/h/${h}/meals/recipes`
const notice = (page: Page, text: string | RegExp) => expect(page.getByRole('status').filter({ hasText: text })).toBeAttached()
const recipeList = (page: Page) => page.getByRole('list', { name: 'Recetas', exact: true })

async function openMenu(page: Page, household = idA) {
  await page.goto(menuPath(household))
  await expect(page.getByRole('heading', { name: 'Menú', level: 1 })).toBeVisible()
  await expect(page.getByText('Cargando el menú…')).toHaveCount(0)
}

async function openRecipes(page: Page, household = idA) {
  await page.goto(recipesPath(household))
  await expect(page.getByRole('heading', { name: 'Recetas', level: 1 })).toBeVisible()
  await expect(page.getByText('Cargando recetas…')).toHaveCount(0)
}

/** Fills the "Nueva receta" sheet by hand, as a member would. */
async function createRecipe(page: Page, r: { title: string; servings: string; ingredients: string[]; step: string; tags: string[]; url?: string }) {
  await page.getByRole('button', { name: 'Nueva receta' }).click()
  const sheet = page.getByRole('dialog', { name: 'Nueva receta' })
  await sheet.getByLabel('Título').fill(r.title)
  await sheet.getByLabel('Raciones').fill(r.servings)
  await sheet.getByLabel('Ingredientes (uno por línea)').fill(r.ingredients.join('\n'))
  await sheet.getByLabel('Paso 1').fill(r.step)
  for (const t of r.tags) {
    await sheet.getByLabel('Nueva etiqueta').fill(t)
    await sheet.getByRole('button', { name: 'Añadir', exact: true }).click()
    await expect(sheet.getByRole('list', { name: 'Etiquetas de la receta' })).toContainText(t)
  }
  if (r.url) await sheet.getByLabel('Enlace de origen (opcional)').fill(r.url)
  await sheet.getByRole('button', { name: 'Guardar', exact: true }).click()
  await expect(page.getByRole('heading', { name: r.title, level: 1 })).toBeVisible()
}

/** The section of a day in the week view. */
const daySection = (page: Page, day: string) => page.locator(`section[aria-labelledby="meals-day-${day}"]`)

test.beforeAll(async ({ playwright }) => {
  // Waiting for the server's code limits may take up to a few minutes when other spec files ran first.
  test.setTimeout(420_000)
  api = await playwright.request.newContext({ baseURL: WEB_URL })
  admin = asSession(api, await apiLogin(api, ADMIN_EMAIL))
  idA = await admin.createHousehold(`Casa Menú ${run}`)
  await admin.addMember(idA, anaEmail, 'Ana')
  await admin.addMember(idA, betoEmail, 'Beto')
  await admin.enableModule(idA, 'meals') // also turns shopping on (dependency)
  idB = await admin.createHousehold(`Casa Ajena ${run}`)
  await admin.addMember(idB, evaEmail, 'Eva')
  await admin.enableModule(idB, 'meals')
  ana = await apiLogin(api, anaEmail)
  beto = await apiLogin(api, betoEmail)
  eva = await apiLogin(api, evaEmail)
  const made = await asSession(api, eva).post('/api/collections/meals_recipes/records', {
    household: idB, title: EVA_RECIPE, servings: 2, ingredients: ['1 pepino'], steps: ['Cortar'], tags: ['ajena'], source_url: '',
  })
  expect(made.ok()).toBe(true)
})

test.afterAll(async () => {
  await api?.dispose()
})

test('A crea dos recetas a mano con etiquetas y enlace de origen; B crea otra', async ({ browser }) => {
  const page = await open(browser, stateOf(ana))
  await openRecipes(page)
  await expect(page.getByRole('heading', { name: 'Aún no hay recetas' })).toBeVisible()
  await createRecipe(page, {
    title: LENTILS, servings: '4', ingredients: ['200 g de lentejas', '1 cebolla', 'sal al gusto'], step: 'Cocer todo.', tags: ['cuchara', 'invierno'], url: SOURCE,
  })
  await expect(page.getByRole('link', { name: /Ver original/ })).toHaveAttribute('href', SOURCE)
  await expect(page.getByText('#cuchara #invierno')).toBeVisible()
  await page.getByRole('link', { name: 'Recetas', exact: true }).first().click()
  await createRecipe(page, { title: SALAD, servings: '2', ingredients: ['250 g de pasta', '2 tomates'], step: 'Mezclar.', tags: ['rápida'] })
  await page.context().close()

  // Beto adds one more; any member can (D6).
  const made = await asSession(api, beto).post('/api/collections/meals_recipes/records', {
    household: idA, title: OMELETTE, servings: 4, ingredients: ['4 huevos', '1 cebolla'], steps: ['Freír', 'Cuajar'], tags: ['rápida', 'huevo'], source_url: '',
  })
  expect(made.ok()).toBe(true)

  const recipes = await serverRecipes(ana)
  expect(recipes.map((r) => r.title).sort()).toEqual([LENTILS, OMELETTE, SALAD].sort())
  const lentils = recipes.find((r) => r.title === LENTILS)!
  expect(lentils).toMatchObject({ tags: ['cuchara', 'invierno'], source_url: SOURCE, servings: 4 })
  expect(lentils.ingredients.map((i) => i.name)).toEqual(['lentejas', 'cebolla', 'sal'])
})

test('buscar por título o ingrediente y filtrar por etiqueta en el recetario', async ({ browser }) => {
  const page = await open(browser, stateOf(beto))
  await openRecipes(page)
  await expect(recipeList(page).getByRole('listitem')).toHaveCount(3)
  const search = page.getByLabel('Buscar por título o ingrediente')

  await search.fill('lentejas')
  await expect(recipeList(page).getByRole('listitem')).toHaveCount(1)
  await expect(recipeList(page)).toContainText(LENTILS)
  await search.fill('huevos') // an ingredient
  await expect(recipeList(page).getByRole('listitem')).toHaveCount(1)
  await expect(recipeList(page)).toContainText(OMELETTE)
  await search.fill('zzz')
  await expect(page.getByRole('heading', { name: 'No hay recetas que coincidan' })).toBeVisible()
  await page.getByRole('button', { name: 'Quitar filtros' }).click()
  await expect(search).toHaveValue('')
  await expect(recipeList(page).getByRole('listitem')).toHaveCount(3)

  const tags = page.getByRole('group', { name: 'Filtrar por etiqueta' })
  await tags.getByRole('button', { name: 'rápida', exact: true }).click()
  await expect(recipeList(page).getByRole('listitem')).toHaveCount(2)
  await expect(recipeList(page)).toContainText(SALAD)
  await expect(recipeList(page)).toContainText(OMELETTE)
  await expect(recipeList(page)).not.toContainText(LENTILS)
  // Tag and text together.
  await search.fill('pasta')
  await expect(recipeList(page).getByRole('listitem')).toHaveCount(1)
  await expect(recipeList(page)).toContainText(SALAD)
  await tags.getByRole('button', { name: 'Todas' }).click()
  await search.fill('')
  await tags.getByRole('button', { name: 'cuchara', exact: true }).click()
  await expect(recipeList(page).getByRole('listitem')).toHaveCount(1)
  await expect(recipeList(page)).toContainText(LENTILS)
  await page.context().close()
})

test('A planifica hoy: comida con receta y cena con texto libre', async ({ browser }) => {
  const page = await open(browser, stateOf(ana))
  await openMenu(page)
  await expect(page.getByText('Aún no hay nada planificado esta semana.')).toBeVisible()
  const day = WEEKDAY(today)

  await page.getByRole('button', { name: `Añadir plato a la comida del ${day}` }).click()
  let sheet = page.getByRole('dialog', { name: 'Añadir plato' })
  await sheet.getByLabel('Buscar receta').fill('lentejas')
  await sheet.getByRole('radio', { name: new RegExp(LENTILS) }).check()
  await expect(sheet.getByRole('spinbutton', { name: 'Raciones' })).toHaveValue('4')
  await sheet.getByRole('button', { name: 'Guardar', exact: true }).click()
  await expect(sheet).toHaveCount(0)
  await notice(page, 'Plato añadido.')

  await page.getByRole('button', { name: `Añadir plato a la cena del ${day}` }).click()
  sheet = page.getByRole('dialog', { name: 'Añadir plato' })
  await sheet.getByText('Texto libre', { exact: true }).click()
  await sheet.getByLabel('Plato', { exact: true }).fill('Sobras')
  await sheet.getByRole('button', { name: 'Guardar', exact: true }).click()
  await expect(sheet).toHaveCount(0)

  const section = daySection(page, today)
  await expect(section).toContainText('Hoy')
  await expect(section.getByRole('list', { name: `Comida del ${day}` })).toContainText(LENTILS)
  await expect(section.getByRole('list', { name: `Cena del ${day}` })).toContainText('Sobras')

  const lentils = await recipeId(ana, LENTILS)
  const dishes = await serverDishes(ana)
  expect(dishes).toHaveLength(2)
  expect(dishes.find((d) => d.slot === 'lunch')).toMatchObject({ recipe: lentils, text: '', servings: 4 })
  expect(dishes.find((d) => d.slot === 'dinner')).toMatchObject({ recipe: '', text: 'Sobras', servings: 0 })
  await page.context().close()
})

test('«Copiar semana anterior» rellena solo los huecos vacíos', async ({ browser }) => {
  const omelette = await recipeId(beto, OMELETTE)
  const post = (data: Record<string, unknown>) => asSession(api, beto).post('/api/collections/meals_menu_entries/records', { household: idA, ...data })
  // Previous week: a dish on a free weekday, and one on today's lunch (already taken this week).
  expect((await post({ day: copyFrom, slot: 'lunch', recipe: omelette, servings: 4 })).ok()).toBe(true)
  expect((await post({ day: addDays(today, -7), slot: 'lunch', text: 'No debe copiarse' })).ok()).toBe(true)

  const page = await open(browser, stateOf(beto))
  await openMenu(page)
  await page.getByRole('button', { name: 'Copiar semana anterior' }).click()
  await notice(page, 'Se ha copiado 1 plato de la semana anterior.')
  const lunch = daySection(page, copyTo).getByRole('list', { name: `Comida del ${WEEKDAY(copyTo)}` })
  await expect(lunch).toContainText(OMELETTE)
  // Today's lunch keeps its own dish only.
  const todayLunch = daySection(page, today).getByRole('list', { name: `Comida del ${WEEKDAY(today)}` })
  await expect(todayLunch.getByRole('listitem')).toHaveCount(1)
  await expect(todayLunch).toContainText(LENTILS)
  await expect(page.getByText('No debe copiarse')).toHaveCount(0)

  // Again: nothing left to copy, no duplicates.
  await page.getByRole('button', { name: 'Copiar semana anterior' }).click()
  await notice(page, /No había nada que copiar/)
  await expect(lunch.getByRole('listitem')).toHaveCount(1)
  expect((await serverDishes(beto)).filter((d) => d.day.startsWith(copyTo))).toHaveLength(1)
  await page.context().close()
})

test('mandar a la compra: desmarcar un producto, ver la lista y reenviar sin duplicar', async ({ browser }) => {
  const page = await open(browser, stateOf(ana))
  await openMenu(page)
  await page.getByRole('button', { name: 'Mandar a la compra' }).click()
  let sheet = page.getByRole('dialog', { name: 'Mandar a la compra' })
  await expect(sheet.getByText('Irán a «Súper».')).toBeVisible()
  // Lentejas (200 g, 1 cebolla, sal) + tortilla (4 huevos, 1 cebolla): the onion is joined.
  const boxes = sheet.getByRole('checkbox')
  await expect(boxes).toHaveCount(4)
  const onion = sheet.getByRole('checkbox', { name: /^Mandar cebolla/ })
  await expect(onion).toBeChecked()
  // The note lists the recipes in menu-day order; the omelette's day (copyTo) can fall before or after today's lentils.
  const forBoth = copyTo < today ? `Para: ${OMELETTE}, ${LENTILS}` : `Para: ${LENTILS}, ${OMELETTE}`
  await expect(sheet.getByRole('listitem').filter({ has: page.getByRole('checkbox', { name: /^Mandar cebolla/ }) })).toContainText(forBoth)
  for (const b of await boxes.all()) await expect(b).toBeChecked()
  await sheet.getByRole('checkbox', { name: /^Mandar sal/ }).uncheck()
  await sheet.getByRole('button', { name: 'Mandar 3 productos' }).click()
  await expect(sheet).toHaveCount(0)
  await notice(page, '3 productos añadidos a «Súper».')

  const items = await serverItems(ana)
  expect(items.map((i) => i.name.toLowerCase()).sort()).toEqual(['cebolla', 'huevos', 'lentejas'])
  for (const i of items) expect(i).toMatchObject({ source: 'recipe', checked: false })

  // They are in the shopping list screen.
  await page.goto(`/h/${idA}/shopping`)
  await expect(page.getByRole('heading', { name: 'Lista de la compra', level: 1 })).toBeVisible()
  for (const name of ['lentejas', 'cebolla', 'huevos']) await expect(page.getByRole('checkbox', { name: new RegExp(`^Marcar ${name}`, 'i') })).toBeVisible()
  await expect(page.getByRole('checkbox', { name: /^Marcar sal/i })).toHaveCount(0)

  // Resend: what is already pending comes unchecked and marked; only the salt goes.
  await openMenu(page)
  await page.getByRole('button', { name: 'Mandar a la compra' }).click()
  sheet = page.getByRole('dialog', { name: 'Mandar a la compra' })
  await expect(sheet.getByRole('checkbox')).toHaveCount(4)
  await expect(sheet.getByText('Ya en la lista')).toHaveCount(3)
  for (const name of [/^Mandar lentejas/, /^Mandar cebolla/, /^Mandar huevos/]) await expect(sheet.getByRole('checkbox', { name })).not.toBeChecked()
  await expect(sheet.getByRole('checkbox', { name: /^Mandar sal/ })).toBeChecked()
  await sheet.getByRole('button', { name: 'Mandar 1 producto' }).click()
  await notice(page, '1 producto añadido a «Súper».')
  const after = await serverItems(ana)
  expect(after.map((i) => i.name.toLowerCase()).sort()).toEqual(['cebolla', 'huevos', 'lentejas', 'sal'])

  // And a third time: everything is already there; nothing is checked, nothing to send.
  await page.getByRole('button', { name: 'Mandar a la compra' }).click()
  sheet = page.getByRole('dialog', { name: 'Mandar a la compra' })
  await expect(sheet.getByText('Ya en la lista')).toHaveCount(4)
  await expect(sheet.getByRole('button', { name: /^Mandar \d+ productos?$/ })).toBeDisabled()
  await sheet.getByRole('button', { name: 'Cancelar' }).click()
  expect(await serverItems(ana)).toHaveLength(4)
  await page.context().close()
})

test('borrar una receta usada en el menú: el plato queda como texto con su título (D14)', async ({ browser }) => {
  const omelette = await recipeId(beto, OMELETTE)
  const page = await open(browser, stateOf(beto))
  await page.goto(`${recipesPath(idA)}/${omelette}`)
  await expect(page.getByRole('heading', { name: OMELETTE, level: 1 })).toBeVisible()
  await page.getByRole('button', { name: 'Borrar', exact: true }).click()
  const sheet = page.getByRole('dialog', { name: 'Borrar receta' })
  await expect(sheet).toContainText('Se usa en 2 platos del menú: se quedarán como texto con su título')
  await sheet.getByRole('button', { name: 'Borrar receta' }).click()
  await expect(page).toHaveURL(new RegExp(`${recipesPath(idA)}$`))
  await expect(recipeList(page)).not.toContainText(OMELETTE)

  // In the menu the dish is still there, now free text (no link, no ingredients).
  await openMenu(page)
  const lunch = daySection(page, copyTo).getByRole('list', { name: `Comida del ${WEEKDAY(copyTo)}` })
  await expect(lunch.getByRole('button', { name: `Editar ${OMELETTE}` })).toBeVisible()
  await expect(lunch.getByRole('link')).toHaveCount(0)
  const dish = (await serverDishes(beto)).find((d) => d.day.startsWith(copyTo))
  expect(dish).toMatchObject({ recipe: '', text: OMELETTE, servings: 4 })
  expect((await serverRecipes(beto)).map((r) => r.title)).not.toContain(OMELETTE)

  // It no longer feeds the shopping preview.
  const preview = await asSession(api, beto).get(`/api/m/meals/households/${idA}/shopping-preview`)
  expect(preview.ok()).toBe(true)
  const names = ((await preview.json()) as { items: { name: string }[] }).items.map((i) => i.name.toLowerCase())
  expect(names).not.toContain('huevos')
  await page.context().close()
})

test('panel: el widget muestra el menú de hoy y abre la receta', async ({ browser }) => {
  const page = await open(browser, stateOf(ana))
  await page.goto(`/h/${idA}`)
  const widget = page.getByRole('region', { name: 'Menú y recetas' })
  await expect(widget).toContainText('Hoy se come')
  await expect(widget.getByRole('list', { name: 'Comida de hoy' })).toContainText(LENTILS)
  await expect(widget.getByRole('list', { name: 'Cena de hoy' })).toContainText('Sobras')
  await widget.getByRole('link', { name: LENTILS }).click()
  await expect(page.getByRole('heading', { name: LENTILS, level: 1 })).toBeVisible()
  await page.goto(`/h/${idA}`)
  await page.getByRole('region', { name: 'Menú y recetas' }).getByRole('link', { name: 'Ver menú' }).click()
  await expect(page).toHaveURL(new RegExp(`${menuPath(idA)}$`))
  await page.context().close()
})

test('aislamiento: alguien de otra casa no ve ni toca recetas ni menú; con el módulo desactivado no hay pantalla, widget ni API', async ({ browser }) => {
  const recipes = await serverRecipes(ana)
  const dishes = await serverDishes(ana)
  expect(recipes).toHaveLength(2)
  expect(dishes.length).toBeGreaterThanOrEqual(3)
  const page = await open(browser, stateOf(eva))
  // Her own household: only her recipe.
  await openRecipes(page, idB)
  await expect(recipeList(page).getByRole('listitem')).toHaveCount(1)
  await expect(recipeList(page)).toContainText(EVA_RECIPE)
  for (const r of recipes) await expect(page.getByText(r.title, { exact: true })).toHaveCount(0)
  await openMenu(page, idB)
  await expect(page.getByText(LENTILS)).toHaveCount(0)
  await expect(page.getByText('Sobras')).toHaveCount(0)

  // Ana's household by URL: back to the selector, nothing on screen.
  await page.goto(menuPath(idA))
  await expect(page).toHaveURL(/\/\?switch=true$/)
  await page.goto(`${recipesPath(idA)}/${recipes[0]!.id}`)
  await expect(page).toHaveURL(/\/\?switch=true$/)
  for (const r of recipes) await expect(page.getByText(r.title, { exact: true })).toHaveCount(0)

  // …and through the API with Eva's session.
  const asEva = asSession(api, eva)
  const headers = { Authorization: eva.token }
  const recipe = recipes[0]!
  const dish = dishes[0]!
  expect(await serverRecipes(eva, idA)).toEqual([])
  expect(await serverDishes(eva, idA)).toEqual([])
  expect((await asEva.get(`/api/collections/meals_recipes/records/${recipe.id}`)).status()).toBe(404)
  expect((await asEva.get(`/api/collections/meals_menu_entries/records/${dish.id}`)).status()).toBe(404)
  expect((await api.patch(`/api/collections/meals_recipes/records/${recipe.id}`, { headers, data: { title: 'Intrusa' } })).status()).toBe(404)
  expect((await api.patch(`/api/collections/meals_menu_entries/records/${dish.id}`, { headers, data: { text: 'Intrusa' } })).status()).toBe(404)
  expect((await api.delete(`/api/collections/meals_recipes/records/${recipe.id}`, { headers })).status()).toBe(404)
  expect((await api.delete(`/api/collections/meals_menu_entries/records/${dish.id}`, { headers })).status()).toBe(404)
  const newRecipe = await asEva.post('/api/collections/meals_recipes/records', { household: idA, title: 'Intrusa', servings: 2, ingredients: [], steps: [], tags: [] })
  expect(newRecipe.status()).toBe(400)
  const newDish = await asEva.post('/api/collections/meals_menu_entries/records', { household: idA, day: today, slot: 'lunch', text: 'Intrusa' })
  expect(newDish.status()).toBe(400)
  // A dish of her household cannot point to a recipe of another.
  const crossed = await asEva.post('/api/collections/meals_menu_entries/records', { household: idB, day: today, slot: 'lunch', recipe: recipe.id })
  expect(crossed.status()).toBe(400)
  // The module routes refuse her too.
  const base = `/api/m/meals/households/${idA}`
  expect((await asEva.get(`${base}/tags`)).status()).toBe(403)
  expect((await asEva.get(`${base}/shopping-preview`)).status()).toBe(403)
  expect((await asEva.post(`${base}/menu/copy-week`, { week: today })).status()).toBe(403)
  expect((await asEva.post(`${base}/send-to-shopping`, { list: '', items: [{ name: 'x', quantity: null, unit: '', note: '' }] })).status()).toBe(403)
  expect(await serverRecipes(ana, idA)).toEqual(recipes)
  expect(await serverDishes(ana, idA)).toEqual(dishes)
  await page.context().close()

  // The module turned off in Ana's household: no page, no widget, no API; the data stays.
  await admin.disableModule(idA, 'meals')
  const member = await open(browser, stateOf(ana))
  await member.goto(`/h/${idA}`)
  await expect(member.getByRole('heading', { name: 'Panel', level: 1 })).toBeVisible()
  await expect(member.getByRole('region', { name: 'Menú y recetas' })).toHaveCount(0)
  await member.goto(menuPath(idA))
  await expect(member.getByRole('heading', { name: 'Este módulo no está activo en esta casa' })).toBeVisible()
  await member.goto(recipesPath(idA))
  await expect(member.getByRole('heading', { name: 'Este módulo no está activo en esta casa' })).toBeVisible()
  for (const r of recipes) await expect(member.getByText(r.title, { exact: true })).toHaveCount(0)
  const asAna = asSession(api, ana)
  expect((await asAna.get(`/api/m/meals/households/${idA}/tags`)).status()).toBe(403)
  expect((await asAna.get(`/api/m/meals/households/${idA}/shopping-preview`)).status()).toBe(403)
  expect(await serverRecipes(ana, idA)).toEqual([])
  expect(await serverDishes(ana, idA)).toEqual([])
  await member.context().close()

  // Back on: the same recipes and menu.
  await admin.enableModule(idA, 'meals')
  expect(await serverRecipes(ana, idA)).toEqual(recipes)
  expect((await serverDishes(ana, idA)).map((d) => d.id)).toEqual(dishes.map((d) => d.id))
})
