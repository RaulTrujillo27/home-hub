import { cleanup, fireEvent, screen, waitFor, within } from '@testing-library/react'
import { pb } from '../../lib/pb'
import { queryClient } from '../../lib/queryClient'
import { apiError, hubCalls, listResult, mockActivity, mockHubSend, moduleItem, renderApp, signIn } from '../../test/utils'
import { modules } from '../index'
import { entriesKey, reportKey } from './api'

const casa = (id: string, name: string, extra: Record<string, unknown> = {}) => ({
  id, collectionId: 'c', collectionName: 'households', name, icon: '🏡', timezone: 'Europe/Madrid', currency: 'EUR', ...extra,
})
const ana = { id: 'u1', email: 'ana@example.com', name: 'Ana' }
const luis = { id: 'u2', name: 'Luis' }

const cat = (id: string, name: string, icon: string, order: number, isDefault = false) => ({
  id, collectionName: 'expense_categories', household: 'h1', name, icon, order, is_default: isDefault,
})
const CATEGORIES = [cat('c1', 'Supermercado', '🛒', 0), cat('c2', 'Ocio', '🎉', 1), cat('c9', 'Otros', '📦', 2, true)]

function entry(id: string, extra: Record<string, unknown> = {}) {
  return {
    id, collectionName: 'expense_entries', household: 'h1', amount: 4520, description: `Gasto ${id}`, category: 'c1',
    date: '2026-11-14 11:00:00.000Z', paid_by: 'u1', created_by: 'u1', updated_by: 'u1',
    created: '2026-11-14 18:00:00.000Z', updated: '2026-11-14 18:00:00.000Z', ...extra,
  }
}

type Report = Record<string, unknown>
const report = (extra: Report = {}): Report => ({
  period: 'month', month: '2026-11', year: 2026, currency: 'EUR', timezone: 'Europe/Madrid',
  total: 0, count: 0, previousTotal: 0, byCategory: [], byPerson: [], unassigned: 0, ...extra,
})
const NOV_REPORT = report({
  total: 5720, count: 2, previousTotal: 305,
  byCategory: [
    { category: 'c1', name: 'Supermercado', icon: '🛒', total: 4520, count: 1 },
    { category: 'c2', name: 'Ocio', icon: '🎉', total: 1200, count: 1 },
  ],
  byPerson: [{ user: 'u1', total: 4520, count: 1 }, { user: 'gone', total: 900, count: 1 }],
  unassigned: 300,
})

type Setup = {
  entries?: unknown[] | Error | ((opts: { filter?: string }, page: number) => unknown)
  categories?: unknown[] | Error
  report?: Report | Error | ((query: Record<string, string>) => Report)
  modules?: Record<string, ReturnType<typeof moduleItem>[] | Error>
  households?: Record<string, ReturnType<typeof casa>>
}

function setup(s: Setup = {}) {
  signIn(ana)
  vi.spyOn(pb.collection('memberships'), 'getFullList').mockImplementation((async (opts?: { filter?: string }) => {
    const h = /"(h\d)"/.exec(opts?.filter ?? '')?.[1] ?? 'h1'
    return [
      { id: 'm1', user: 'u1', household: h, role: 'member', nickname: 'Anita', relation: '', color: '#2563EB', expand: { user: ana } },
      { id: 'm2', user: 'u2', household: h, role: 'member', nickname: '', relation: '', color: '#FDE68A', expand: { user: luis } },
    ]
  }) as never)
  const households = s.households ?? { h1: casa('h1', 'Casa Pérez') }
  vi.spyOn(pb.collection('households'), 'getOne').mockImplementation((async (id: string) => households[id] ?? casa(id, id)) as never)
  mockActivity()
  const send = mockHubSend(s.modules ?? { h1: [moduleItem('expenses', true)] }, (path: string, options: { query?: Record<string, string> }) => {
    if (!path.includes('/report')) return {}
    const r = s.report ?? NOV_REPORT
    if (r instanceof Error) throw r
    return typeof r === 'function' ? r(options.query ?? {}) : structuredClone(r)
  })
  const categories = vi.spyOn(pb.collection('expense_categories'), 'getFullList').mockImplementation((async () => {
    const c = s.categories ?? CATEGORIES
    if (c instanceof Error) throw c
    return structuredClone(c)
  }) as never)
  const entries = vi.spyOn(pb.collection('expense_entries'), 'getList').mockImplementation((async (page: number, _per: number, opts: { filter?: string }) => {
    const e = s.entries ?? [entry('e1', { description: 'Mercadona' })]
    if (e instanceof Error) throw e
    if (typeof e === 'function') return e(opts, page)
    return listResult(structuredClone(e))
  }) as never)
  return { send, categories, entries }
}

const sheet = () => screen.getByRole('dialog')
const change = (label: string | RegExp, value: string) => fireEvent.change(within(sheet()).getByLabelText(label), { target: { value } })

beforeEach(() => {
  vi.useFakeTimers({ toFake: ['Date'] })
  vi.setSystemTime(new Date('2026-11-15T10:00:00Z'))
})

afterEach(() => {
  cleanup()
  vi.useRealTimers()
  vi.restoreAllMocks()
  pb.authStore.clear()
  queryClient.clear()
  localStorage.clear()
})

describe('registro', () => {
  it('Gastos está registrado con su manifiesto completo y sin dependencias', () => {
    const m = modules.find((x) => x.id === 'expenses')
    expect(m).toMatchObject({ name: 'Gastos', dependencies: [] })
    expect(m?.Widget).toBeDefined()
    expect(m?.description).toBeTruthy()
  })

  it('las claves de caché van bajo la casa', () => {
    expect(entriesKey('h1')[0]).toBe('household')
    expect(entriesKey('h1')[1]).toBe('h1')
    expect(reportKey('h2', { month: '2026-11' }).slice(0, 3)).toEqual(['household', 'h2', 'expenses'])
  })
})

describe('pantalla de gastos', () => {
  it('muestra el mes actual de la casa, su total y los gastos agrupados por día', async () => {
    const { entries } = setup({
      entries: [
        entry('e1', { description: 'Mercadona', amount: 4520, date: '2026-11-14 11:00:00.000Z' }),
        entry('e2', { description: 'Cine', amount: 1200, category: 'c2', paid_by: '', date: '2026-11-14 11:00:00.000Z' }),
        entry('e3', { description: 'Pan', amount: 300, paid_by: 'u2', date: '2026-11-02 11:00:00.000Z' }),
      ],
    })
    renderApp('/h/h1/expenses')
    expect(await screen.findByRole('heading', { level: 1, name: 'Gastos' })).toBeInTheDocument()
    expect(await screen.findByRole('heading', { name: 'noviembre de 2026' })).toBeInTheDocument()
    expect(await screen.findByText(/Total de noviembre/)).toHaveTextContent('Total de noviembre de 2026: 57,20 €')
    const mercadona = await screen.findByRole('button', { name: /Mercadona/ })
    expect(mercadona).toHaveTextContent('Supermercado')
    expect(mercadona).toHaveTextContent('Anita')
    expect(mercadona).toHaveTextContent('45,20 €')
    expect(screen.getByRole('button', { name: /Cine/ })).toHaveTextContent('Sin indicar')
    expect(screen.getByRole('button', { name: /Pan/ })).toHaveTextContent('Luis')
    expect(screen.getByRole('heading', { name: 'sábado, 14 de noviembre' })).toBeInTheDocument()
    expect(screen.getByRole('heading', { name: 'lunes, 2 de noviembre' })).toBeInTheDocument()
    expect(entries).toHaveBeenCalledWith(1, expect.any(Number), expect.objectContaining({
      filter: 'household = "h1" && date >= "2026-10-31 23:00:00.000Z" && date < "2026-11-30 23:00:00.000Z"',
      sort: '-date,-created',
    }))
  })

  it('carga: esqueleto mientras llegan los gastos', async () => {
    const { entries } = setup()
    entries.mockReturnValue(new Promise(() => {}))
    renderApp('/h/h1/expenses')
    expect(await screen.findByText('Cargando gastos…')).toBeInTheDocument()
  })

  it('vacío: invita a añadir el primero', async () => {
    setup({ entries: [], report: report() })
    renderApp('/h/h1/expenses')
    expect(await screen.findByRole('heading', { name: 'Aún no hay gastos en noviembre' })).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'Añadir el primer gasto' }))
    expect(screen.getByRole('dialog', { name: 'Añadir gasto' })).toBeInTheDocument()
  })

  it('vacío: sin tarjeta de total a cero encima del aviso', async () => {
    setup({ entries: [], report: report() })
    renderApp('/h/h1/expenses')
    expect(await screen.findByRole('heading', { name: 'Aún no hay gastos en noviembre' })).toBeInTheDocument()
    expect(screen.queryByText(/Total de noviembre/)).not.toBeInTheDocument()
  })

  it('error esperado (sin conexión): aviso en línea con Reintentar', async () => {
    const { entries } = setup({ entries: apiError(0, 'Failed to fetch') })
    renderApp('/h/h1/expenses')
    expect(await screen.findByText(/No se puede conectar/)).toBeInTheDocument()
    entries.mockResolvedValue(listResult([entry('e1', { description: 'Mercadona' })]) as never)
    fireEvent.click(screen.getAllByRole('button', { name: 'Reintentar' })[0]!)
    expect(await screen.findByRole('button', { name: /Mercadona/ })).toBeInTheDocument()
  })

  it('sin conexión, si fallan los gastos y el total, un solo aviso; Reintentar recupera los dos', async () => {
    let offline = true
    const { entries } = setup({
      entries: apiError(0, 'Failed to fetch'),
      report: () => {
        if (offline) throw apiError(0, 'Failed to fetch')
        return structuredClone(NOV_REPORT)
      },
    })
    renderApp('/h/h1/expenses')
    expect(await screen.findByText(/No se puede conectar/)).toBeInTheDocument()
    await waitFor(() => expect(screen.getAllByRole('button', { name: 'Reintentar' })).toHaveLength(1))
    offline = false
    entries.mockResolvedValue(listResult([entry('e1', { description: 'Mercadona' })]) as never)
    fireEvent.click(screen.getByRole('button', { name: 'Reintentar' }))
    expect(await screen.findByRole('button', { name: /Mercadona/ })).toBeInTheDocument()
    expect(await screen.findByText(/Total de noviembre/)).toHaveTextContent('57,20 €')
    expect(screen.queryByText(/No se puede conectar/)).not.toBeInTheDocument()
  })

  it('filtra por categoría y por persona; vacío por filtro con «Quitar filtros»', async () => {
    const { entries } = setup({
      entries: (opts: { filter?: string }) => listResult(opts.filter?.includes('category') ? [] : [entry('e1', { description: 'Mercadona' })]),
    })
    renderApp('/h/h1/expenses')
    await screen.findByRole('button', { name: /Mercadona/ })
    fireEvent.change(screen.getByLabelText('Categoría'), { target: { value: 'c2' } })
    expect(await screen.findByRole('heading', { name: 'No hay gastos de Ocio en noviembre' })).toBeInTheDocument()
    expect(entries).toHaveBeenLastCalledWith(1, expect.any(Number), expect.objectContaining({ filter: expect.stringContaining('category = "c2"') }))
    fireEvent.click(screen.getByRole('button', { name: 'Quitar filtros' }))
    expect(await screen.findByRole('button', { name: /Mercadona/ })).toBeInTheDocument()
    expect(screen.getByLabelText('Categoría')).toHaveValue('')

    fireEvent.change(screen.getByLabelText('Pagado por'), { target: { value: '-' } })
    await waitFor(() => expect(entries).toHaveBeenLastCalledWith(1, expect.any(Number), expect.objectContaining({ filter: expect.stringContaining('paid_by = ""') })))
    fireEvent.change(screen.getByLabelText('Pagado por'), { target: { value: 'u2' } })
    await waitFor(() => expect(entries).toHaveBeenLastCalledWith(1, expect.any(Number), expect.objectContaining({ filter: expect.stringContaining('paid_by = "u2"') })))
  })

  it('navega al mes anterior con su rango en la zona de la casa', async () => {
    const { entries } = setup()
    renderApp('/h/h1/expenses')
    await screen.findByRole('button', { name: /Mercadona/ })
    fireEvent.click(screen.getByRole('button', { name: 'Mes anterior' }))
    expect(await screen.findByRole('heading', { name: 'octubre de 2026' })).toBeInTheDocument()
    await waitFor(() => expect(entries).toHaveBeenLastCalledWith(1, expect.any(Number), expect.objectContaining({
      filter: 'household = "h1" && date >= "2026-09-30 22:00:00.000Z" && date < "2026-10-31 23:00:00.000Z"',
    })))
  })

  it('carga incremental: «Cargar más» pide la página siguiente', async () => {
    const { entries } = setup({
      entries: (_o: unknown, page: number) =>
        page === 1 ? listResult([entry('e1', { description: 'Mercadona' })], 1, 2) : listResult([entry('e2', { description: 'Farmacia' })], 2, 2),
    })
    renderApp('/h/h1/expenses')
    await screen.findByRole('button', { name: /Mercadona/ })
    fireEvent.click(screen.getByRole('button', { name: 'Cargar más' }))
    expect(await screen.findByRole('button', { name: /Farmacia/ })).toBeInTheDocument()
    expect(entries).toHaveBeenLastCalledWith(2, expect.any(Number), expect.anything())
    expect(screen.queryByRole('button', { name: 'Cargar más' })).not.toBeInTheDocument()
  })

  it('al cambiar de casa no se mezclan datos', async () => {
    setup({
      modules: { h1: [moduleItem('expenses', true)], h2: [moduleItem('expenses', true)] },
      households: { h1: casa('h1', 'Casa Pérez'), h2: casa('h2', 'Casa Playa') },
      entries: (opts: { filter?: string }) =>
        listResult([entry('x', { description: opts.filter?.includes('"h2"') ? 'Gasto de la playa' : 'Gasto de Pérez' })]),
    })
    const router = renderApp('/h/h1/expenses')
    await screen.findByRole('button', { name: /Gasto de Pérez/ })
    await router.navigate({ to: '/h/$householdId/$moduleId', params: { householdId: 'h2', moduleId: 'expenses' } })
    expect(await screen.findByRole('button', { name: /Gasto de la playa/ })).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: /Gasto de Pérez/ })).not.toBeInTheDocument()
  })
})

describe('añadir, editar y borrar', () => {
  it('añade un gasto: importe en céntimos, 12:00 locales en UTC, pagado por quien lo apunta; anuncia y refresca', async () => {
    setup({ entries: [] , report: report() })
    const create = vi.spyOn(pb.collection('expense_entries'), 'create').mockResolvedValue(entry('e9') as never)
    renderApp('/h/h1/expenses')
    await screen.findByRole('heading', { name: 'Aún no hay gastos en noviembre' })
    fireEvent.click(screen.getAllByRole('button', { name: 'Añadir gasto' })[0]!)
    const dialog = screen.getByRole('dialog', { name: 'Añadir gasto' })
    const amount = within(dialog).getByLabelText('Importe (€)')
    expect(amount).toHaveAttribute('inputmode', 'decimal')
    expect(amount).toHaveFocus()
    expect(within(dialog).getByLabelText('Fecha')).toHaveValue('2026-11-15')
    expect(await within(dialog).findByRole('option', { name: /Supermercado/ })).toBeInTheDocument()
    await waitFor(() => expect(within(dialog).getByLabelText('Pagado por')).toHaveValue('u1'))

    change('Importe (€)', '12,345')
    change('Descripción', 'Mercadona')
    fireEvent.click(within(dialog).getByRole('button', { name: 'Guardar' }))
    expect(within(dialog).getByText('El importe admite como máximo 2 decimales.')).toBeInTheDocument()
    expect(create).not.toHaveBeenCalled()

    change('Importe (€)', '1.234,5')
    change('Fecha', '2026-10-31')
    fireEvent.change(within(dialog).getByLabelText('Categoría'), { target: { value: 'c2' } })
    fireEvent.click(within(dialog).getByRole('button', { name: 'Guardar' }))
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument())
    expect(create).toHaveBeenCalledWith({
      household: 'h1', amount: 123450, description: 'Mercadona', category: 'c2', date: '2026-10-31 11:00:00.000Z', paid_by: 'u1',
    })
    expect(await screen.findByText('Gasto guardado.')).toBeInTheDocument()
  })

  it('«Sin indicar» envía paid_by vacío', async () => {
    setup()
    const create = vi.spyOn(pb.collection('expense_entries'), 'create').mockResolvedValue(entry('e9') as never)
    renderApp('/h/h1/expenses')
    await screen.findByRole('button', { name: /Mercadona/ })
    fireEvent.click(screen.getByRole('button', { name: 'Añadir gasto' }))
    await within(sheet()).findByRole('option', { name: /Supermercado/ })
    change('Importe (€)', '3')
    change('Descripción', 'Luz')
    change('Pagado por', '')
    fireEvent.click(within(sheet()).getByRole('button', { name: 'Guardar' }))
    await waitFor(() => expect(create).toHaveBeenCalledWith(expect.objectContaining({ amount: 300, paid_by: '', category: 'c1' })))
  })

  it('el error del servidor se muestra en línea, en español', async () => {
    setup()
    vi.spyOn(pb.collection('expense_entries'), 'create').mockRejectedValue(apiError(400, 'La fecha debe estar entre el año 2000 y dentro de un año como máximo.'))
    renderApp('/h/h1/expenses')
    await screen.findByRole('button', { name: /Mercadona/ })
    fireEvent.click(screen.getByRole('button', { name: 'Añadir gasto' }))
    await within(sheet()).findByRole('option', { name: /Supermercado/ })
    change('Importe (€)', '3')
    change('Descripción', 'Luz')
    fireEvent.click(within(sheet()).getByRole('button', { name: 'Guardar' }))
    expect(await within(sheet()).findByText('La fecha debe estar entre el año 2000 y dentro de un año como máximo.')).toBeInTheDocument()
  })

  it('edita un gasto de otro miembro con sus datos cargados', async () => {
    setup({ entries: [entry('e1', { description: 'Mercadona', amount: 123456, paid_by: 'u2', created_by: 'u2', date: '2026-10-31 23:30:00.000Z' })] })
    const update = vi.spyOn(pb.collection('expense_entries'), 'update').mockResolvedValue(entry('e1') as never)
    renderApp('/h/h1/expenses')
    fireEvent.click(await screen.findByRole('button', { name: /Mercadona/ }))
    const dialog = screen.getByRole('dialog', { name: 'Editar gasto' })
    expect(within(dialog).getByLabelText('Importe (€)')).toHaveValue('1234,56')
    expect(within(dialog).getByLabelText('Descripción')).toHaveValue('Mercadona')
    // 23:30 UTC on 31 Oct is already 1 Nov in Madrid.
    expect(within(dialog).getByLabelText('Fecha')).toHaveValue('2026-11-01')
    await waitFor(() => expect(within(dialog).getByLabelText('Pagado por')).toHaveValue('u2'))
    change('Importe (€)', '10')
    fireEvent.click(within(dialog).getByRole('button', { name: 'Guardar cambios' }))
    await waitFor(() => expect(update).toHaveBeenCalledWith('e1', {
      amount: 1000, description: 'Mercadona', category: 'c1', date: '2026-11-01 11:00:00.000Z', paid_by: 'u2',
    }))
  })

  it('si el gasto ya no existe al guardar, lo dice y refresca la lista', async () => {
    const { entries } = setup()
    vi.spyOn(pb.collection('expense_entries'), 'update').mockRejectedValue(apiError(404, "The requested resource wasn't found."))
    renderApp('/h/h1/expenses')
    fireEvent.click(await screen.findByRole('button', { name: /Mercadona/ }))
    const calls = entries.mock.calls.length
    fireEvent.click(within(sheet()).getByRole('button', { name: 'Guardar cambios' }))
    expect(await within(sheet()).findByText('Este gasto ya no existe.')).toBeInTheDocument()
    await waitFor(() => expect(entries.mock.calls.length).toBeGreaterThan(calls))
  })

  it('borra con confirmación y lo anuncia', async () => {
    setup()
    const remove = vi.spyOn(pb.collection('expense_entries'), 'delete').mockResolvedValue(true)
    renderApp('/h/h1/expenses')
    fireEvent.click(await screen.findByRole('button', { name: /Mercadona/ }))
    fireEvent.click(within(sheet()).getByRole('button', { name: 'Borrar gasto' }))
    expect(within(sheet()).getByText('¿Borrar «Mercadona» de 45,20 €?')).toBeInTheDocument()
    fireEvent.click(within(sheet()).getByRole('button', { name: 'No, volver' }))
    expect(remove).not.toHaveBeenCalled()
    fireEvent.click(within(sheet()).getByRole('button', { name: 'Borrar gasto' }))
    fireEvent.click(within(sheet()).getByRole('button', { name: 'Sí, borrar' }))
    await waitFor(() => expect(remove).toHaveBeenCalledWith('e1'))
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument())
    expect(await screen.findByText('Gasto borrado.')).toBeInTheDocument()
  })
})

describe('informe', () => {
  it('mes: total, diferencia con el anterior y barras con su número por categoría y persona', async () => {
    const { send } = setup()
    renderApp('/h/h1/expenses')
    fireEvent.click(await screen.findByRole('button', { name: 'Informe' }))
    expect(await screen.findByText(/Total de noviembre de 2026/)).toHaveTextContent('57,20 €')
    expect(screen.getByText(/más que en octubre/)).toHaveTextContent('54,15 € más que en octubre')
    const byCategory = screen.getByRole('list', { name: 'Por categoría' })
    const rows = within(byCategory).getAllByRole('listitem')
    expect(rows[0]).toHaveTextContent('Supermercado')
    expect(rows[0]).toHaveTextContent('45,20 €')
    expect(rows[0]).toHaveTextContent('79 %')
    const byPerson = within(screen.getByRole('list', { name: 'Por persona' })).getAllByRole('listitem')
    expect(byPerson.map((r) => r.textContent)).toEqual([
      expect.stringContaining('Anita'), expect.stringContaining('Antiguo miembro'), expect.stringContaining('Sin indicar'),
    ])
    expect(hubCalls(send)).toContainEqual(['/api/m/expenses/households/h1/report', expect.objectContaining({ query: { month: '2026-11' } })])
  })

  it('sin gastos en el periodo anterior no compara importes: lo dice', async () => {
    setup({ report: { ...NOV_REPORT, previousTotal: 0 } })
    renderApp('/h/h1/expenses')
    fireEvent.click(await screen.findByRole('button', { name: 'Informe' }))
    expect(await screen.findByText('No hubo gastos en octubre')).toBeInTheDocument()
    expect(screen.queryByText(/más que en octubre/)).not.toBeInTheDocument()
  })

  it('año: total anual, 12 meses y por categoría', async () => {
    const months = Array.from({ length: 12 }, (_, i) => ({ month: `2026-${String(i + 1).padStart(2, '0')}`, total: i === 10 ? 5720 : 0, count: i === 10 ? 2 : 0 }))
    const { send } = setup({ report: (q) => (q.year ? report({ period: 'year', month: undefined, total: 5720, count: 2, months, byCategory: NOV_REPORT.byCategory }) : NOV_REPORT) })
    renderApp('/h/h1/expenses')
    fireEvent.click(await screen.findByRole('button', { name: 'Informe' }))
    fireEvent.click(await screen.findByRole('button', { name: 'Año' }))
    expect(await screen.findByText(/Total de 2026/)).toHaveTextContent('57,20 €')
    const monthRows = within(screen.getByRole('list', { name: 'Por mes' })).getAllByRole('listitem')
    expect(monthRows).toHaveLength(12)
    expect(monthRows[10]).toHaveTextContent('nov')
    expect(monthRows[10]).toHaveTextContent('57,20 €')
    // Months without expenses stay (12 rows, same text) but are dimmed; months with expenses are not.
    expect(monthRows[0]).toHaveAttribute('data-empty', 'true')
    expect(monthRows[10]).not.toHaveAttribute('data-empty')
    expect(screen.getByRole('list', { name: 'Por categoría' })).toBeInTheDocument()
    expect(hubCalls(send)).toContainEqual(['/api/m/expenses/households/h1/report', expect.objectContaining({ query: { year: '2026' } })])
  })

  it('vacío: sin informe con ceros', async () => {
    setup({ report: report() })
    renderApp('/h/h1/expenses')
    fireEvent.click(await screen.findByRole('button', { name: 'Informe' }))
    expect(await screen.findByRole('heading', { name: 'No hay gastos en noviembre de 2026' })).toBeInTheDocument()
    expect(screen.queryByRole('list', { name: 'Por categoría' })).not.toBeInTheDocument()
  })

  it('un 403 se muestra como error esperado', async () => {
    setup({ report: apiError(403, 'No tienes acceso.') })
    renderApp('/h/h1/expenses')
    fireEvent.click(await screen.findByRole('button', { name: 'Informe' }))
    expect(await screen.findByText(/Ya no tienes acceso a los gastos de esta casa/)).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Reintentar' })).toBeInTheDocument()
  })

  it('exporta el CSV del periodo por la ruta del servidor', async () => {
    setup()
    const fetchMock = vi.fn().mockResolvedValue(new Response('Fecha;Importe\r\n', {
      status: 200, headers: { 'Content-Disposition': 'attachment; filename="gastos-2026-11.csv"', 'Content-Type': 'text/csv' },
    }))
    vi.stubGlobal('fetch', fetchMock)
    const createUrl = vi.fn(() => 'blob:x')
    const revoke = vi.fn()
    Object.assign(URL, { createObjectURL: createUrl, revokeObjectURL: revoke })
    const click = vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(() => {})
    renderApp('/h/h1/expenses')
    fireEvent.click(await screen.findByRole('button', { name: 'Informe' }))
    fireEvent.click(await screen.findByRole('button', { name: 'Exportar CSV' }))
    await waitFor(() => expect(click).toHaveBeenCalled())
    const [url, init] = fetchMock.mock.calls[0]!
    expect(String(url)).toMatch(/\/api\/m\/expenses\/households\/h1\/export\.csv\?month=2026-11$/)
    expect(new Headers(init.headers).get('Authorization')).toBe(pb.authStore.token)
    expect(click.mock.instances[0]).toHaveAttribute('download', 'gastos-2026-11.csv')
    vi.unstubAllGlobals()
  })

  it('el CSV sin conexión da un error claro en línea', async () => {
    setup()
    vi.stubGlobal('fetch', vi.fn().mockRejectedValue(new TypeError('Failed to fetch')))
    renderApp('/h/h1/expenses')
    fireEvent.click(await screen.findByRole('button', { name: 'Informe' }))
    fireEvent.click(await screen.findByRole('button', { name: 'Exportar CSV' }))
    expect(await screen.findByText(/No se puede conectar/)).toBeInTheDocument()
    vi.unstubAllGlobals()
  })
})

describe('categorías', () => {
  async function openCategories() {
    renderApp('/h/h1/expenses')
    fireEvent.click(await screen.findByRole('button', { name: 'Categorías' }))
    return screen.findByRole('list', { name: 'Categorías' })
  }

  it('lista en orden; crea una nueva al final', async () => {
    setup()
    const create = vi.spyOn(pb.collection('expense_categories'), 'create').mockResolvedValue(cat('c5', 'Mascotas', '🐶', 3) as never)
    const list = await openCategories()
    expect(within(list).getAllByRole('listitem').map((li) => li.textContent)).toEqual([
      expect.stringContaining('Supermercado'), expect.stringContaining('Ocio'), expect.stringContaining('Otros'),
    ])
    fireEvent.click(screen.getByRole('button', { name: 'Nueva categoría' }))
    change('Nombre', '  Mascotas ')
    change(/Icono/, '🐶')
    fireEvent.click(within(sheet()).getByRole('button', { name: 'Guardar' }))
    await waitFor(() => expect(create).toHaveBeenCalledWith({ household: 'h1', name: 'Mascotas', icon: '🐶', order: 3 }))
    expect(await screen.findByText('Categoría guardada.')).toBeInTheDocument()
  })

  it('renombra; un nombre repetido se muestra en línea', async () => {
    setup()
    const update = vi.spyOn(pb.collection('expense_categories'), 'update').mockRejectedValue(apiError(400, 'Ya existe una categoría con ese nombre.'))
    await openCategories()
    fireEvent.click(screen.getByRole('button', { name: 'Editar Ocio' }))
    expect(within(sheet()).getByLabelText('Nombre')).toHaveValue('Ocio')
    change('Nombre', 'Supermercado')
    fireEvent.click(within(sheet()).getByRole('button', { name: 'Guardar' }))
    expect(await within(sheet()).findByText('Ya existe una categoría con ese nombre.')).toBeInTheDocument()
    expect(update).toHaveBeenCalledWith('c2', { name: 'Supermercado', icon: '🎉' })
  })

  it('subir y bajar reordenan con botones accesibles', async () => {
    setup()
    const update = vi.spyOn(pb.collection('expense_categories'), 'update').mockResolvedValue({} as never)
    await openCategories()
    expect(screen.getByRole('button', { name: 'Subir Supermercado' })).toBeDisabled()
    expect(screen.getByRole('button', { name: 'Bajar Otros' })).toBeDisabled()
    fireEvent.click(screen.getByRole('button', { name: 'Subir Ocio' }))
    await waitFor(() => expect(update).toHaveBeenCalledTimes(2))
    expect(update).toHaveBeenCalledWith('c2', { order: 0 })
    expect(update).toHaveBeenCalledWith('c1', { order: 1 })
    expect(await screen.findByText('Ocio pasa al puesto 1.')).toBeInTheDocument()
  })

  it('borrar pide adónde mover los gastos («Otros» por defecto); «Otros» no se borra', async () => {
    const { send } = setup()
    await openCategories()
    fireEvent.click(screen.getByRole('button', { name: 'Editar Otros' }))
    expect(within(sheet()).queryByRole('button', { name: 'Borrar categoría' })).not.toBeInTheDocument()
    expect(within(sheet()).getByText(/no se puede borrar/)).toBeInTheDocument()
    fireEvent.click(within(sheet()).getByRole('button', { name: 'Cancelar' }))

    fireEvent.click(screen.getByRole('button', { name: 'Editar Ocio' }))
    fireEvent.click(within(sheet()).getByRole('button', { name: 'Borrar categoría' }))
    const moveTo = within(sheet()).getByLabelText('Mover sus gastos a')
    expect(moveTo).toHaveValue('c9')
    expect(within(moveTo).queryByRole('option', { name: /Ocio/ })).not.toBeInTheDocument()
    fireEvent.change(moveTo, { target: { value: 'c1' } })
    send.mockClear()
    mockHubSend({ h1: [moduleItem('expenses', true)] }, { moved: 2 })
    fireEvent.click(within(sheet()).getByRole('button', { name: 'Sí, borrar' }))
    await waitFor(() => expect(hubCalls(send)).toContainEqual([
      '/api/m/expenses/households/h1/categories/c2', expect.objectContaining({ method: 'DELETE', query: { moveTo: 'c1' } }),
    ]))
    expect(await screen.findByText('Categoría borrada. 2 gastos movidos a Supermercado.')).toBeInTheDocument()
  })

  it('error al cargar las categorías: en línea con Reintentar', async () => {
    setup({ categories: apiError(0, 'Failed to fetch') })
    renderApp('/h/h1/expenses')
    fireEvent.click(await screen.findByRole('button', { name: 'Categorías' }))
    expect(await screen.findByText(/No se puede conectar/)).toBeInTheDocument()
  })
})

describe('widget del panel', () => {
  it('gastado este mes, categoría principal y «Añadir gasto» abre el formulario', async () => {
    setup()
    renderApp('/h/h1')
    expect(await screen.findByText(/Gastado este mes/)).toHaveTextContent('57,20 €')
    expect(screen.getByText(/Más gasto/)).toHaveTextContent('Supermercado')
    fireEvent.click(screen.getByRole('button', { name: 'Añadir gasto' }))
    expect(screen.getByRole('dialog', { name: 'Añadir gasto' })).toBeInTheDocument()
  })

  it('vacío: aún no hay gastos este mes', async () => {
    setup({ report: report() })
    renderApp('/h/h1')
    expect(await screen.findByText('Aún no hay gastos este mes.')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Añadir gasto' })).toBeInTheDocument()
  })

  it('error con reintentar', async () => {
    setup({ report: apiError(0, 'Failed to fetch') })
    renderApp('/h/h1')
    expect(await screen.findByText(/No se puede conectar/)).toBeInTheDocument()
  })

  it('un error inesperado (500) no se queda en línea: va al ErrorBoundary del widget', async () => {
    setup({ report: apiError(500, 'boom') })
    vi.spyOn(console, 'error').mockImplementation(() => {})
    renderApp('/h/h1')
    await waitFor(() => expect(screen.queryByText(/Gastado este mes/)).not.toBeInTheDocument())
    expect(await screen.findByText('No se ha podido mostrar «Gastos».', {}, { timeout: 4000 })).toBeInTheDocument()
  })
})
