import { readdirSync, readFileSync } from 'node:fs'
import { join } from 'node:path'
import { cleanup, fireEvent, screen, waitFor, within } from '@testing-library/react'
import { pb } from '../../lib/pb'
import { queryClient } from '../../lib/queryClient'
import { apiError, hubCalls, listResult, mockActivity, mockHubSend, moduleItem, renderApp, signIn } from '../../test/utils'
import { modules } from '../index'
import { menuKey, recipesKey } from './api'

const casa = (id: string, name: string, extra: Record<string, unknown> = {}) => ({
  id, collectionId: 'c', collectionName: 'households', name, icon: '🏡', timezone: 'Europe/Madrid', currency: 'EUR', ...extra,
})
const ana = { id: 'u1', email: 'ana@example.com', name: 'Ana' }

type Rec = Record<string, unknown>

function recipe(id: string, title: string, extra: Rec = {}) {
  return {
    id, collectionName: 'meals_recipes', household: 'h1', title, servings: 4, total_minutes: 45,
    ingredients: [
      { text: '200 g de lentejas', quantity: 200, unit: 'g', name: 'lentejas' },
      { text: '2 dientes de ajo', quantity: 2, unit: 'diente', name: 'ajo' },
      { text: 'sal al gusto', quantity: null, unit: '', name: 'sal' },
    ],
    steps: ['Lavar las lentejas.', 'Cocer 40 minutos.'], tags: ['cuchara', 'rápida'], source_url: '',
    created_by: 'u1', updated_by: 'u1', created: '2026-11-01 10:00:00.000Z', updated: '2026-11-01 10:00:00.000Z', ...extra,
  }
}
const RECIPES = [recipe('r1', 'Lentejas'), recipe('r2', 'Tortilla de patatas', { servings: 2, total_minutes: 30, tags: ['huevo'] })]

function dish(id: string, day: string, slot: 'lunch' | 'dinner', extra: Rec = {}) {
  return {
    id, collectionName: 'meals_menu_entries', household: 'h1', day: `${day} 11:00:00.000Z`, slot, position: 0, recipe: '', text: '',
    servings: 0, created_by: 'u1', updated_by: 'u1', ...extra,
  }
}
const withRecipe = (r: ReturnType<typeof recipe>) => ({ recipe: r.id, servings: r.servings, expand: { recipe: { id: r.id, title: r.title, servings: r.servings } } })
const WEEK = [
  dish('d1', '2026-11-30', 'lunch', withRecipe(RECIPES[0]!)),
  dish('d2', '2026-11-30', 'dinner', { text: 'Sobras' }),
  dish('d3', '2026-12-02', 'lunch', { ...withRecipe(RECIPES[1]!), position: 0 }),
  dish('d4', '2026-12-02', 'lunch', { text: 'Ensalada', position: 1 }),
]

const line = (key: string, name: string, quantity: number | null, unit: string, extra: Rec = {}) => ({
  key, name, quantity, unit, note: 'Para: Lentejas', recipes: ['r1'], in_list: false, ...extra,
})
const SUPER = { id: 'l1', name: 'Súper', is_default: true }
const PREVIEW = {
  from: '2026-11-30', to: '2026-12-06', list: SUPER, lists: [SUPER], max_items: 100,
  items: [line('ajo|diente', 'ajo', 2, 'diente'), line('lentejas|g', 'lentejas', 200, 'g'), line('sal|', 'sal', null, '', { in_list: true })],
}

type Fn = (path: string, options: { method?: string; body?: Rec; query?: Record<string, string> }) => unknown
type Setup = {
  entries?: unknown[] | Error | ((filter: string) => unknown[])
  recipes?: unknown[] | Error
  route?: Fn
  modules?: Record<string, ReturnType<typeof moduleItem>[] | Error>
  households?: Record<string, ReturnType<typeof casa>>
}

function setup(s: Setup = {}) {
  signIn(ana)
  vi.spyOn(pb.collection('memberships'), 'getFullList').mockImplementation((async (opts?: { filter?: string }) => {
    const h = /"(h\d)"/.exec(opts?.filter ?? '')?.[1] ?? 'h1'
    return [{ id: 'm1', user: 'u1', household: h, role: 'member', nickname: 'Anita', relation: '', color: '#2563EB', expand: { user: ana } }]
  }) as never)
  const households = s.households ?? { h1: casa('h1', 'Casa Pérez') }
  vi.spyOn(pb.collection('households'), 'getOne').mockImplementation((async (id: string) => households[id] ?? casa(id, id)) as never)
  mockActivity()
  const send = mockHubSend(s.modules ?? { h1: [moduleItem('meals', true, ['shopping'])] }, (path: string, options: Parameters<Fn>[1]) => {
    if (s.route) {
      const res = s.route(path, options ?? {})
      if (res !== undefined) return res
    }
    if (path.endsWith('/tags')) return { tags: ['cuchara', 'rápida', 'huevo'] }
    if (path.endsWith('/shopping-preview')) return structuredClone(PREVIEW)
    if (path.endsWith('/send-to-shopping')) return { added: (options.body?.items as unknown[]).length, list: SUPER }
    if (path.endsWith('/menu/copy-week')) return { copied: 3, week: '2026-11-30' }
    return {}
  })
  const entries = vi.spyOn(pb.collection('meals_menu_entries'), 'getFullList').mockImplementation((async (opts?: { filter?: string }) => {
    const e = s.entries ?? WEEK
    if (e instanceof Error) throw e
    return structuredClone(typeof e === 'function' ? e(opts?.filter ?? '') : e)
  }) as never)
  const recipes = vi.spyOn(pb.collection('meals_recipes'), 'getList').mockImplementation((async () => {
    const r = s.recipes ?? RECIPES
    if (r instanceof Error) throw r
    return listResult(structuredClone(r), 1, 1, 50)
  }) as never)
  const getRecipe = vi.spyOn(pb.collection('meals_recipes'), 'getOne').mockImplementation((async (id: string) => {
    const r = (s.recipes instanceof Error ? [] : (s.recipes ?? RECIPES)) as ReturnType<typeof recipe>[]
    const found = r.find((x) => x.id === id)
    if (!found) throw apiError(404, "The requested resource wasn't found.")
    return structuredClone(found)
  }) as never)
  return { send, entries, recipes, getRecipe }
}

const filterOf = (o: unknown) => String((o as { filter?: string } | undefined)?.filter)

const routeCalls = (send: Parameters<typeof hubCalls>[0]) =>
  hubCalls(send).filter(([path]) => String(path).startsWith('/api/m/meals/')) as [string, { method?: string; body?: Rec; query?: Rec }][]

beforeEach(() => {
  vi.useFakeTimers({ toFake: ['Date'] })
  // Monday 30 Nov 2026, 11:00 in Madrid.
  vi.setSystemTime(new Date('2026-11-30T10:00:00Z'))
})

afterEach(() => {
  cleanup()
  vi.useRealTimers()
  vi.restoreAllMocks()
  pb.authStore.clear()
  queryClient.clear()
  localStorage.clear()
})

describe('registro y aislamiento', () => {
  it('Menú está registrado con su manifiesto y depende de la compra (igual que Dependencies() del servidor)', () => {
    const m = modules.find((x) => x.id === 'meals')
    expect(m).toMatchObject({ name: 'Menú y recetas', dependencies: ['shopping'] })
    expect(m?.Widget).toBeDefined()
    expect(m?.description).toBeTruthy()
  })

  it('las claves de caché van bajo la casa', () => {
    expect(menuKey('h1').slice(0, 3)).toEqual(['household', 'h1', 'meals'])
    expect(recipesKey('h2').slice(0, 3)).toEqual(['household', 'h2', 'meals'])
  })

  it('la web de meals no importa nada de shopping ni lee sus colecciones, ni pide nada fuera del servidor', () => {
    const dir = join(process.cwd(), 'src', 'modules', 'meals')
    for (const file of readdirSync(dir).filter((f) => /\.tsx?$/.test(f) && !f.includes('.test.'))) {
      const src = readFileSync(join(dir, file), 'utf8')
      expect(src, file).not.toMatch(/from ['"]\.\.\/shopping/)
      expect(src, file).not.toMatch(/shopping_/)
      expect(src, file).not.toMatch(/\bfetch\(/)
    }
  })
})

describe('Menú semanal', () => {
  it('semana de lunes a domingo con Comida y Cena, platos de receta y de texto; botones de 44 px', async () => {
    const { entries } = setup()
    renderApp('/h/h1/meals')
    expect(await screen.findByRole('heading', { level: 1, name: 'Menú' })).toBeInTheDocument()
    expect(screen.getByText('30 nov – 6 dic')).toBeInTheDocument()
    const monday = await screen.findByRole('region', { name: /lunes, 30 de noviembre/ })
    expect(within(monday).getByText('Hoy')).toBeInTheDocument()
    const lunch = within(monday).getByRole('list', { name: 'Comida del lunes' })
    expect(within(lunch).getByRole('link', { name: 'Lentejas' })).toHaveAttribute('href', '/h/h1/meals/recipes/r1')
    expect(within(monday).getByRole('list', { name: 'Cena del lunes' })).toHaveTextContent('Sobras')
    const wednesday = screen.getByRole('region', { name: /miércoles, 2 de diciembre/ })
    const items = within(within(wednesday).getByRole('list', { name: 'Comida del miércoles' })).getAllByRole('listitem')
    expect(items.map((i) => i.textContent)).toEqual([expect.stringContaining('Tortilla de patatas'), expect.stringContaining('Ensalada')])
    expect(screen.getAllByRole('region', { name: /de (noviembre|diciembre)/ })).toHaveLength(7)
    const add = within(monday).getByRole('button', { name: 'Añadir plato a la comida del lunes' })
    expect(add.className).toContain('min-h-11')
    // The records filter covers Monday to Sunday in the household zone.
    const filter = filterOf(entries.mock.calls[0]![0])
    expect(filter).toContain('2026-11-29 23:00:00.000Z')
    expect(filter).toContain('2026-12-06 23:00:00.000Z')
    expect(filter).toContain('"h1"')
  })

  it('navega a la semana siguiente y a la anterior', async () => {
    const { entries } = setup()
    renderApp('/h/h1/meals')
    await screen.findByText('Sobras')
    fireEvent.click(screen.getByRole('button', { name: 'Semana siguiente' }))
    expect(await screen.findByText('7 dic – 13 dic')).toBeInTheDocument()
    await waitFor(() => expect(entries.mock.calls.some(([o]) => filterOf(o).includes('2026-12-06 23:00:00.000Z') && filterOf(o).includes('2026-12-13 23:00:00.000Z'))).toBe(true))
    fireEvent.click(screen.getByRole('button', { name: 'Semana anterior' }))
    fireEvent.click(screen.getByRole('button', { name: 'Semana anterior' }))
    expect(await screen.findByText('23 nov – 29 nov')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Ir a esta semana' })).toBeInTheDocument()
  })

  it('semana vacía: aviso con qué hacer', async () => {
    setup({ entries: [] })
    renderApp('/h/h1/meals')
    expect(await screen.findByText(/Aún no hay nada planificado esta semana/)).toBeInTheDocument()
  })

  it('error con reintentar y 403 como acceso perdido', async () => {
    setup({ entries: apiError(0, 'Failed to fetch') })
    renderApp('/h/h1/meals')
    expect(await screen.findByText(/No se puede conectar/)).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Reintentar' })).toBeInTheDocument()
  })

  it('un 403 de /api/m/meals muestra que se ha perdido el acceso', async () => {
    setup({ route: (path) => { if (path.endsWith('/menu/copy-week')) throw apiError(403, 'No eres miembro de esta casa.') } })
    renderApp('/h/h1/meals')
    await screen.findByText('Sobras')
    fireEvent.click(screen.getByRole('button', { name: 'Copiar semana anterior' }))
    expect(await screen.findByText(/Ya no tienes acceso al menú de esta casa/)).toBeInTheDocument()
  })

  it('añade un plato de texto libre a la cena del miércoles', async () => {
    setup()
    const create = vi.spyOn(pb.collection('meals_menu_entries'), 'create').mockResolvedValue(dish('d9', '2026-12-02', 'dinner', { text: 'Cena fuera' }) as never)
    renderApp('/h/h1/meals')
    await screen.findByText('Sobras')
    fireEvent.click(screen.getByRole('button', { name: 'Añadir plato a la cena del miércoles' }))
    const dialog = screen.getByRole('dialog', { name: 'Añadir plato' })
    expect(within(dialog).getByText('Cena del miércoles, 2 de diciembre')).toBeInTheDocument()
    fireEvent.click(within(dialog).getByRole('radio', { name: 'Texto libre' }))
    fireEvent.click(within(dialog).getByRole('button', { name: 'Guardar' }))
    expect(within(dialog).getByText('Escribe el plato.')).toBeInTheDocument()
    fireEvent.change(within(dialog).getByLabelText('Plato'), { target: { value: '  Cena fuera ' } })
    fireEvent.click(within(dialog).getByRole('button', { name: 'Guardar' }))
    await waitFor(() => expect(create).toHaveBeenCalledWith({ household: 'h1', day: '2026-12-02', slot: 'dinner', recipe: '', text: 'Cena fuera', servings: 0 }))
    expect(await screen.findByText('Plato añadido.')).toBeInTheDocument()
  })

  it('añade una receta: busca, elige y toma sus raciones por defecto', async () => {
    const { recipes } = setup()
    const create = vi.spyOn(pb.collection('meals_menu_entries'), 'create').mockResolvedValue(dish('d9', '2026-12-01', 'lunch') as never)
    renderApp('/h/h1/meals')
    await screen.findByText('Sobras')
    fireEvent.click(screen.getByRole('button', { name: 'Añadir plato a la comida del martes' }))
    const dialog = screen.getByRole('dialog', { name: 'Añadir plato' })
    fireEvent.change(within(dialog).getByLabelText('Buscar receta'), { target: { value: 'torti' } })
    await waitFor(() => expect(recipes.mock.calls.some(([, , o]) => String((o as { filter?: string })?.filter).includes('torti'))).toBe(true))
    fireEvent.click(await within(dialog).findByRole('radio', { name: /Tortilla de patatas/ }))
    expect(within(dialog).getByLabelText('Raciones')).toHaveValue(2)
    fireEvent.change(within(dialog).getByLabelText('Raciones'), { target: { value: '3' } })
    fireEvent.click(within(dialog).getByRole('button', { name: 'Guardar' }))
    await waitFor(() => expect(create).toHaveBeenCalledWith({ household: 'h1', day: '2026-12-01', slot: 'lunch', recipe: 'r2', text: '', servings: 3 }))
  })

  it('edita y quita un plato', async () => {
    setup()
    const del = vi.spyOn(pb.collection('meals_menu_entries'), 'delete').mockResolvedValue(true)
    renderApp('/h/h1/meals')
    fireEvent.click(await screen.findByRole('button', { name: 'Editar Sobras' }))
    const dialog = screen.getByRole('dialog', { name: 'Editar plato' })
    expect(within(dialog).getByLabelText('Plato')).toHaveValue('Sobras')
    fireEvent.click(within(dialog).getByRole('button', { name: 'Quitar del menú' }))
    await waitFor(() => expect(del).toHaveBeenCalledWith('d2'))
    expect(await screen.findByText('Plato quitado del menú.')).toBeInTheDocument()
  })

  it('un hueco con 4 platos ya no ofrece añadir', async () => {
    const four = [0, 1, 2, 3].map((p) => dish(`x${p}`, '2026-11-30', 'lunch', { text: `Plato ${p}`, position: p }))
    setup({ entries: four })
    renderApp('/h/h1/meals')
    await screen.findByText('Plato 3')
    expect(screen.queryByRole('button', { name: 'Añadir plato a la comida del lunes' })).not.toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Añadir plato a la cena del lunes' })).toBeInTheDocument()
  })

  it('copiar la semana anterior avisa de cuántos platos se copiaron', async () => {
    const { send } = setup()
    renderApp('/h/h1/meals')
    await screen.findByText('Sobras')
    fireEvent.click(screen.getByRole('button', { name: 'Copiar semana anterior' }))
    const notice = await screen.findByText('Se han copiado 3 platos de la semana anterior.')
    expect(notice.closest('[aria-live]')).toHaveAttribute('aria-live', 'polite')
    expect(routeCalls(send)[0]).toEqual(['/api/m/meals/households/h1/menu/copy-week', expect.objectContaining({ method: 'POST', body: { week: '2026-11-30' } })])
  })

  it('copiar sin nada que copiar lo explica', async () => {
    setup({ route: (path) => (path.endsWith('/menu/copy-week') ? { copied: 0, week: '2026-11-30' } : undefined) })
    renderApp('/h/h1/meals')
    await screen.findByText('Sobras')
    fireEvent.click(screen.getByRole('button', { name: 'Copiar semana anterior' }))
    expect(await screen.findByText(/No había nada que copiar/)).toBeInTheDocument()
  })

  it('al cambiar de casa no se mezclan menús', async () => {
    setup({
      modules: { h1: [moduleItem('meals', true, ['shopping'])], h2: [moduleItem('meals', true, ['shopping'])] },
      households: { h1: casa('h1', 'Casa Pérez'), h2: casa('h2', 'Casa Playa') },
      entries: (filter) => [dish('z', '2026-11-30', 'lunch', { text: filter.includes('"h2"') ? 'Paella' : 'Cocido' })],
    })
    const router = renderApp('/h/h1/meals')
    await screen.findByText('Cocido')
    await router.navigate({ to: '/h/$householdId/$moduleId', params: { householdId: 'h2', moduleId: 'meals' } })
    expect(await screen.findByText('Paella')).toBeInTheDocument()
    expect(screen.queryByText('Cocido')).not.toBeInTheDocument()
  })
})

describe('Mandar a la compra', () => {
  async function open() {
    renderApp('/h/h1/meals')
    await screen.findByText('Sobras')
    fireEvent.click(screen.getByRole('button', { name: 'Mandar a la compra' }))
    return screen.getByRole('dialog', { name: 'Mandar a la compra' })
  }

  it('ingredientes de la semana visible, «Ya en la lista» desmarcado, se manda solo lo marcado y se refresca la compra', async () => {
    const { send } = setup()
    const invalidate = vi.spyOn(queryClient, 'invalidateQueries')
    const dialog = await open()
    expect(within(dialog).getByLabelText('Desde')).toHaveValue('2026-11-30')
    expect(within(dialog).getByLabelText('Hasta')).toHaveValue('2026-12-06')
    const ajo = await within(dialog).findByRole('checkbox', { name: 'Mandar ajo (2 diente)' })
    expect(ajo).toBeChecked()
    expect(within(dialog).getByRole('checkbox', { name: 'Mandar lentejas (200 g)' })).toBeChecked()
    const sal = within(dialog).getByRole('checkbox', { name: 'Mandar sal' })
    expect(sal).not.toBeChecked()
    expect(within(dialog).getByText('Ya en la lista')).toBeInTheDocument()
    expect(within(dialog).queryByLabelText('Lista')).not.toBeInTheDocument()
    expect(within(dialog).getByText(/Irán a «Súper»/)).toBeInTheDocument()

    fireEvent.click(ajo)
    expect(within(dialog).getByRole('button', { name: 'Mandar 1 producto' })).toBeInTheDocument()
    fireEvent.click(within(dialog).getByRole('button', { name: 'Mandar 1 producto' }))
    expect(await screen.findByText('1 producto añadido a «Súper».')).toBeInTheDocument()
    const sent = routeCalls(send).find(([p]) => p.endsWith('/send-to-shopping'))!
    expect(sent[1]).toMatchObject({ method: 'POST', body: { list: 'l1', items: [{ name: 'lentejas', quantity: 200, unit: 'g', note: 'Para: Lentejas' }] } })
    const preview = routeCalls(send).find(([p]) => p.endsWith('/shopping-preview'))!
    expect(preview[1].query).toMatchObject({ from: '2026-11-30', to: '2026-12-06', list: '' })
    expect(invalidate).toHaveBeenCalledWith({ queryKey: ['household', 'h1', 'shopping'] })
  })

  it('con varias listas se elige el destino y se vuelve a pedir la vista previa', async () => {
    const casaLista = { id: 'l2', name: 'Farmacia', is_default: false }
    const { send } = setup({
      route: (path, o) => (path.endsWith('/shopping-preview') ? { ...structuredClone(PREVIEW), lists: [SUPER, casaLista], list: o.query?.list === 'l2' ? casaLista : SUPER } : undefined),
    })
    const dialog = await open()
    const select = await within(dialog).findByLabelText('Lista')
    expect(select).toHaveValue('l1')
    fireEvent.change(select, { target: { value: 'l2' } })
    await waitFor(() => expect(routeCalls(send).some(([p, o]) => p.endsWith('/shopping-preview') && o.query?.list === 'l2')).toBe(true))
  })

  it('el periodo es de 1 a 14 días: avisa sin pedir nada', async () => {
    const { send } = setup()
    const dialog = await open()
    await within(dialog).findByRole('checkbox', { name: 'Mandar ajo (2 diente)' })
    const before = routeCalls(send).length
    fireEvent.change(within(dialog).getByLabelText('Hasta'), { target: { value: '2026-12-20' } })
    expect(within(dialog).getByText('El periodo debe ser de 1 a 14 días.')).toBeInTheDocument()
    expect(routeCalls(send)).toHaveLength(before)
  })

  it('sin platos con receta: vacío', async () => {
    setup({ route: (path) => (path.endsWith('/shopping-preview') ? { ...structuredClone(PREVIEW), items: [] } : undefined) })
    const dialog = await open()
    expect(await within(dialog).findByText('No hay ingredientes que mandar')).toBeInTheDocument()
  })

  it('un error esperado al mandar se ve dentro del Sheet', async () => {
    setup({ route: (path) => { if (path.endsWith('/send-to-shopping')) throw apiError(400, 'Esa lista no existe en esta casa.') } })
    const dialog = await open()
    fireEvent.click(await within(dialog).findByRole('button', { name: 'Mandar 2 productos' }))
    expect(await within(dialog).findByText('Esa lista no existe en esta casa.')).toBeInTheDocument()
  })
})

describe('Recetas', () => {
  it('lista con tiempo, raciones y etiquetas; enlace a cada receta', async () => {
    setup()
    renderApp('/h/h1/meals/recipes')
    expect(await screen.findByRole('heading', { level: 1, name: 'Recetas' })).toBeInTheDocument()
    const list = await screen.findByRole('list', { name: 'Recetas' })
    const link = within(list).getByRole('link', { name: /Lentejas/ })
    expect(link).toHaveAttribute('href', '/h/h1/meals/recipes/r1')
    expect(link).toHaveTextContent('45 min · 4 raciones')
    expect(link.className).toContain('min-h-11')
  })

  it('busca por título o ingrediente y filtra por etiqueta', async () => {
    const { recipes } = setup()
    renderApp('/h/h1/meals/recipes')
    await screen.findByRole('list', { name: 'Recetas' })
    fireEvent.change(screen.getByLabelText('Buscar por título o ingrediente'), { target: { value: 'ajo' } })
    await waitFor(() => {
      const f = String((recipes.mock.calls.at(-1)![2] as { filter: string }).filter)
      expect(f).toContain('title ~')
      expect(f).toContain('ingredients ~')
      expect(f).toContain('ajo')
    })
    fireEvent.click(await screen.findByRole('button', { name: 'cuchara' }))
    await waitFor(() => expect(String((recipes.mock.calls.at(-1)![2] as { filter: string }).filter)).toContain('tags ~'))
    expect(screen.getByRole('button', { name: 'cuchara' })).toHaveAttribute('aria-pressed', 'true')
  })

  it('vacío: sin recetas, y vacío por búsqueda', async () => {
    setup({ recipes: [] })
    renderApp('/h/h1/meals/recipes')
    expect(await screen.findByText('Aún no hay recetas')).toBeInTheDocument()
    fireEvent.change(screen.getByLabelText('Buscar por título o ingrediente'), { target: { value: 'zzz' } })
    expect(await screen.findByText('No hay recetas que coincidan')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Quitar filtros' })).toBeInTheDocument()
  })

  it('error con reintentar', async () => {
    setup({ recipes: apiError(0, 'Failed to fetch') })
    renderApp('/h/h1/meals/recipes')
    expect(await screen.findByText(/No se puede conectar/)).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Reintentar' })).toBeInTheDocument()
  })

  it('crea una receta: líneas de ingredientes, pasos, etiquetas con sugerencias y enlace de origen', async () => {
    setup()
    const invalidate = vi.spyOn(queryClient, 'invalidateQueries')
    const create = vi.spyOn(pb.collection('meals_recipes'), 'create').mockResolvedValue(recipe('r9', 'Cocido') as never)
    const router = renderApp('/h/h1/meals/recipes')
    await screen.findByRole('list', { name: 'Recetas' })
    fireEvent.click(screen.getByRole('button', { name: 'Nueva receta' }))
    const dialog = screen.getByRole('dialog', { name: 'Nueva receta' })
    expect(within(dialog).getByLabelText('Título')).toHaveFocus()
    fireEvent.click(within(dialog).getByRole('button', { name: 'Guardar' }))
    expect(within(dialog).getByText('Escribe el título.')).toBeInTheDocument()
    expect(create).not.toHaveBeenCalled()

    fireEvent.change(within(dialog).getByLabelText('Título'), { target: { value: ' Cocido ' } })
    fireEvent.change(within(dialog).getByLabelText('Raciones'), { target: { value: '6' } })
    fireEvent.change(within(dialog).getByLabelText('Tiempo total (minutos, opcional)'), { target: { value: '180' } })
    fireEvent.change(within(dialog).getByLabelText('Ingredientes (uno por línea)'), { target: { value: '300 g de garbanzos\n\n1 hueso de jamón\n' } })
    fireEvent.change(within(dialog).getByLabelText('Paso 1'), { target: { value: 'Poner en remojo.' } })
    fireEvent.click(within(dialog).getByRole('button', { name: 'Añadir paso' }))
    fireEvent.change(within(dialog).getByLabelText('Paso 2'), { target: { value: 'Cocer.' } })
    fireEvent.click(await within(dialog).findByRole('button', { name: 'Añadir etiqueta cuchara' }))
    fireEvent.change(within(dialog).getByLabelText('Nueva etiqueta'), { target: { value: '  Invierno  ' } })
    fireEvent.click(within(dialog).getByRole('button', { name: 'Añadir' }))
    expect(within(dialog).getByRole('button', { name: 'Quitar etiqueta invierno' })).toBeInTheDocument()
    fireEvent.change(within(dialog).getByLabelText('Enlace de origen (opcional)'), { target: { value: 'ftp://x' } })
    fireEvent.click(within(dialog).getByRole('button', { name: 'Guardar' }))
    expect(within(dialog).getByText('El enlace debe empezar por http:// o https://.')).toBeInTheDocument()
    fireEvent.change(within(dialog).getByLabelText('Enlace de origen (opcional)'), { target: { value: 'https://example.com/cocido' } })
    fireEvent.click(within(dialog).getByRole('button', { name: 'Guardar' }))
    await waitFor(() =>
      expect(create).toHaveBeenCalledWith({
        household: 'h1', title: 'Cocido', servings: 6, total_minutes: 180,
        ingredients: ['300 g de garbanzos', '1 hueso de jamón'], steps: ['Poner en remojo.', 'Cocer.'],
        tags: ['cuchara', 'invierno'], source_url: 'https://example.com/cocido',
      }),
    )
    // Creating a recipe records "recipe_created" (D13) and opens it.
    await waitFor(() => expect(invalidate).toHaveBeenCalledWith({ queryKey: ['household', 'h1', 'activity'] }))
    await waitFor(() => expect(router.state.location.pathname).toBe('/h/h1/meals/recipes/r9'))
  })

  it('un 400 del servidor se ve en el formulario', async () => {
    setup()
    vi.spyOn(pb.collection('meals_recipes'), 'create').mockRejectedValue(apiError(400, 'Esta casa ya tiene el máximo de 2000 recetas.'))
    renderApp('/h/h1/meals/recipes')
    await screen.findByRole('list', { name: 'Recetas' })
    fireEvent.click(screen.getByRole('button', { name: 'Nueva receta' }))
    const dialog = screen.getByRole('dialog', { name: 'Nueva receta' })
    fireEvent.change(within(dialog).getByLabelText('Título'), { target: { value: 'Cocido' } })
    fireEvent.click(within(dialog).getByRole('button', { name: 'Guardar' }))
    expect(await within(dialog).findByText('Esta casa ya tiene el máximo de 2000 recetas.')).toBeInTheDocument()
  })
})

describe('Receta', () => {
  it('detalle con selector de raciones que escala al vuelo, pasos y enlace al original seguro', async () => {
    setup({ recipes: [recipe('r1', 'Lentejas', { source_url: 'https://example.com/lentejas' })] })
    renderApp('/h/h1/meals/recipes/r1')
    expect(await screen.findByRole('heading', { level: 1, name: 'Lentejas' })).toBeInTheDocument()
    const ingredients = screen.getByRole('list', { name: 'Ingredientes' })
    expect(within(ingredients).getAllByRole('listitem').map((li) => li.textContent)).toEqual(['200 g de lentejas', '2 dientes de ajo', 'sal al gusto'])
    expect(screen.getByRole('status', { name: 'Raciones' })).toHaveTextContent('4 raciones')
    fireEvent.click(screen.getByRole('button', { name: 'Más raciones' }))
    fireEvent.click(screen.getByRole('button', { name: 'Más raciones' }))
    expect(screen.getByRole('status', { name: 'Raciones' })).toHaveTextContent('6 raciones')
    expect(within(ingredients).getAllByRole('listitem').map((li) => li.textContent)).toEqual(['300 g de lentejas', '3 dientes de ajo', 'sal al gusto'])
    expect(screen.getByRole('button', { name: 'Menos raciones' }).className).toContain('min-h-11')
    expect(within(screen.getByRole('list', { name: 'Pasos' })).getAllByRole('listitem')).toHaveLength(2)
    const original = screen.getByRole('link', { name: /Ver original/ })
    expect(original).toHaveAttribute('href', 'https://example.com/lentejas')
    expect(original).toHaveAttribute('rel', 'noopener noreferrer')
    expect(original).toHaveAttribute('target', '_blank')
  })

  it('nunca enlaza algo que no sea http/https', async () => {
    setup({ recipes: [recipe('r1', 'Lentejas', { source_url: 'javascript:alert(1)' })] })
    renderApp('/h/h1/meals/recipes/r1')
    await screen.findByRole('heading', { level: 1, name: 'Lentejas' })
    expect(screen.queryByRole('link', { name: /Ver original/ })).not.toBeInTheDocument()
  })

  it('receta borrada o de otra casa: no existe', async () => {
    setup({ recipes: [recipe('r1', 'Lentejas', { household: 'h2' })] })
    renderApp('/h/h1/meals/recipes/r1')
    expect(await screen.findByText('Esta receta ya no existe')).toBeInTheDocument()
    cleanup()
    renderApp('/h/h1/meals/recipes/nope')
    expect(await screen.findByText('Esta receta ya no existe')).toBeInTheDocument()
    expect(screen.getByRole('link', { name: 'Volver a las recetas' })).toHaveAttribute('href', '/h/h1/meals/recipes')
  })

  it('borrar avisa de cuántos platos del menú la usan (D14)', async () => {
    setup()
    vi.spyOn(pb.collection('meals_menu_entries'), 'getList').mockResolvedValue(listResult([dish('d1', '2026-11-30', 'lunch')], 1, 1, 1) as never)
    const del = vi.spyOn(pb.collection('meals_recipes'), 'delete').mockResolvedValue(true)
    const router = renderApp('/h/h1/meals/recipes/r1')
    fireEvent.click(await screen.findByRole('button', { name: 'Borrar' }))
    const dialog = screen.getByRole('dialog', { name: 'Borrar receta' })
    expect(await within(dialog).findByText(/Se usa en 1 plato del menú/)).toBeInTheDocument()
    fireEvent.click(within(dialog).getByRole('button', { name: 'Borrar receta' }))
    await waitFor(() => expect(del).toHaveBeenCalledWith('r1'))
    await waitFor(() => expect(router.state.location.pathname).toBe('/h/h1/meals/recipes'))
  })

  it('edita la receta conservando las líneas que no cambian', async () => {
    setup()
    const update = vi.spyOn(pb.collection('meals_recipes'), 'update').mockResolvedValue(recipe('r1', 'Lentejas') as never)
    renderApp('/h/h1/meals/recipes/r1')
    fireEvent.click(await screen.findByRole('button', { name: 'Editar' }))
    const dialog = screen.getByRole('dialog', { name: 'Editar receta' })
    const area = within(dialog).getByLabelText('Ingredientes (uno por línea)')
    expect(area).toHaveValue('200 g de lentejas\n2 dientes de ajo\nsal al gusto')
    fireEvent.change(area, { target: { value: '200 g de lentejas\n3 dientes de ajo\nsal al gusto' } })
    fireEvent.click(within(dialog).getByRole('button', { name: 'Guardar' }))
    await waitFor(() => expect(update).toHaveBeenCalled())
    const body = update.mock.calls[0]![1] as Rec
    expect(body.ingredients).toEqual([
      { text: '200 g de lentejas', quantity: 200, unit: 'g', name: 'lentejas' },
      '3 dientes de ajo',
      { text: 'sal al gusto', quantity: null, unit: '', name: 'sal' },
    ])
    expect(body).not.toHaveProperty('household')
    expect(await screen.findByText('Receta guardada.')).toBeInTheDocument()
  })

  it('añadir al menú desde la receta', async () => {
    setup()
    const create = vi.spyOn(pb.collection('meals_menu_entries'), 'create').mockResolvedValue(dish('d9', '2026-11-30', 'dinner') as never)
    renderApp('/h/h1/meals/recipes/r1')
    fireEvent.click(await screen.findByRole('button', { name: 'Añadir al menú' }))
    const dialog = screen.getByRole('dialog', { name: 'Añadir al menú' })
    expect(within(dialog).getByLabelText('Día')).toHaveValue('2026-11-30')
    fireEvent.change(within(dialog).getByLabelText('Comida o cena'), { target: { value: 'dinner' } })
    fireEvent.click(within(dialog).getByRole('button', { name: 'Guardar' }))
    await waitFor(() => expect(create).toHaveBeenCalledWith({ household: 'h1', day: '2026-11-30', slot: 'dinner', recipe: 'r1', text: '', servings: 4 }))
  })
})

describe('widget «Hoy se come»', () => {
  it('comida y cena de hoy; cada plato con receta abre su receta', async () => {
    setup()
    renderApp('/h/h1')
    const lunch = await screen.findByRole('list', { name: 'Comida de hoy' })
    expect(within(lunch).getByRole('link', { name: 'Lentejas' })).toHaveAttribute('href', '/h/h1/meals/recipes/r1')
    expect(screen.getByRole('list', { name: 'Cena de hoy' })).toHaveTextContent('Sobras')
    expect(screen.getByRole('link', { name: 'Ver menú' })).toBeInTheDocument()
  })

  it('vacío: nada planificado y «Planificar»', async () => {
    setup({ entries: [] })
    renderApp('/h/h1')
    expect(await screen.findByText('No hay nada planificado para hoy.')).toBeInTheDocument()
    expect(screen.getByRole('link', { name: 'Planificar' })).toHaveAttribute('href', '/h/h1/meals')
  })

  it('error con reintentar', async () => {
    setup({ entries: apiError(0, 'Failed to fetch') })
    renderApp('/h/h1')
    expect(await screen.findByText(/No se puede conectar/)).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Reintentar' })).toBeInTheDocument()
  })

  it('un error inesperado (500) va al ErrorBoundary del widget', async () => {
    setup({ entries: apiError(500, 'boom') })
    vi.spyOn(console, 'error').mockImplementation(() => {})
    renderApp('/h/h1')
    expect(await screen.findByText('No se ha podido mostrar «Menú y recetas».', {}, { timeout: 4000 })).toBeInTheDocument()
  })
})
