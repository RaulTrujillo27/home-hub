import { cleanup, fireEvent, screen, waitFor, within } from '@testing-library/react'
import { pb } from '../../lib/pb'
import { queryClient } from '../../lib/queryClient'
import { apiError, hubCalls, mockActivity, mockHubSend, moduleItem, renderApp, signIn } from '../../test/utils'
import { modules } from '../index'
import { eventKey, occurrencesKey } from './api'

const casa = (id: string, name: string, extra: Record<string, unknown> = {}) => ({
  id, collectionId: 'c', collectionName: 'households', name, icon: '🏡', timezone: 'Europe/Madrid', currency: 'EUR', ...extra,
})
const ana = { id: 'u1', email: 'ana@example.com', name: 'Ana' }
const luis = { id: 'u2', name: 'Luis' }

type Item = Record<string, unknown>
/** An occurrence as GET /occurrences answers it (times in UTC; Madrid is UTC+1 in December). */
const occ = (event: string, title: string, day: string, extra: Item = {}): Item => ({
  event, day, start: `${day} 09:00:00.000Z`, end: `${day} 10:00:00.000Z`, all_day: false, title, color: 'blue', members: [], location: '',
  has_notes: false, reminder: 'none', recurring: false, exception: '', days: [day], ...extra,
})
const allDay = (event: string, title: string, first: string, last = first, extra: Item = {}): Item => {
  const days: string[] = []
  for (let d = new Date(`${first}T12:00:00Z`); d <= new Date(`${last}T12:00:00Z`); d.setUTCDate(d.getUTCDate() + 1)) days.push(d.toISOString().slice(0, 10))
  return occ(event, title, first, { all_day: true, start: `${first} 11:00:00.000Z`, end: `${last} 11:00:00.000Z`, days, ...extra })
}

// Server order: first day, all-day first, start, title.
const ITEMS: Item[] = [
  allDay('e2', 'Cumpleaños de Luis', '2026-12-01', '2026-12-01', { recurring: true, members: ['u2'], color: 'pink' }),
  occ('e5', 'Desayuno', '2026-12-01', { start: '2026-12-01 07:00:00.000Z', end: '2026-12-01 08:00:00.000Z' }),
  occ('e1', 'Médico', '2026-12-01', { start: '2026-12-01 10:30:00.000Z', end: '2026-12-01 11:30:00.000Z', members: ['u1'], location: 'Centro de salud', reminder: '1h' }),
  occ('e6', 'Reunión del cole', '2026-12-02', { start: '2026-12-02 15:00:00.000Z', end: '2026-12-02 16:00:00.000Z' }),
  occ('e7', 'Cena con amigos', '2026-12-02', { start: '2026-12-02 19:00:00.000Z', end: '2026-12-02 21:00:00.000Z' }),
  occ('e3', 'Natación', '2026-12-03', {
    start: '2026-12-03 16:00:00.000Z', end: '2026-12-03 17:00:00.000Z', recurring: true, members: ['u1', 'u2', 'u9'], has_notes: true, color: 'teal',
  }),
  allDay('e4', 'Viaje', '2026-12-05', '2026-12-07', { color: 'orange' }),
]

function event(id: string, title: string, extra: Item = {}) {
  return {
    id, collectionName: 'calendar_events', household: 'h1', title, all_day: false, start: '2026-12-01 10:30:00.000Z', end: '2026-12-01 11:30:00.000Z',
    repeat: 'none', repeat_until: '', members: [], location: '', notes: '', color: 'blue', reminder: 'none', created_by: 'u1', updated_by: 'u1',
    created: '2026-11-01 10:00:00.000Z', updated: '2026-11-01 10:00:00.000Z', ...extra,
  }
}
const EVENTS: Record<string, ReturnType<typeof event>> = {
  e1: event('e1', 'Médico', { members: ['u1'], location: 'Centro de salud', reminder: '1h' }),
  e3: event('e3', 'Natación', {
    start: '2026-12-03 16:00:00.000Z', end: '2026-12-03 17:00:00.000Z', repeat: 'weekly', members: ['u1', 'u2', 'u9'], notes: 'Llevar gorro', color: 'teal',
  }),
  e4: event('e4', 'Viaje', { all_day: true, start: '2026-12-05 11:00:00.000Z', end: '2026-12-07 11:00:00.000Z', color: 'orange' }),
}

type Setup = {
  items?: Item[] | Error | ((from: string, to: string, path: string) => Item[])
  events?: Record<string, unknown> | Error
  exceptions?: unknown[]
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
  const send = mockHubSend(s.modules ?? { h1: [moduleItem('calendar', true)] }, (path: string, options: { method?: string }) => {
    if (path.includes('/occurrences?')) {
      const q = new URLSearchParams(path.split('?')[1])
      const from = q.get('from')!
      const to = q.get('to')!
      const tz = Object.values(households).find((h) => path.includes(`/${h.id}/`))?.timezone ?? 'Europe/Madrid'
      const src = s.items ?? ITEMS
      if (src instanceof Error) throw src
      const items = typeof src === 'function' ? src(from, to, path) : src.filter((i) => (i.days as string[]).some((d) => d >= from && d <= to))
      return { from, to, today: '', timezone: tz, truncated: false, items: structuredClone(items) }
    }
    if (options?.method === 'PUT') return { exception: { id: 'x9' } }
    return null
  })
  const events = pb.collection('calendar_events')
  const getOne = vi.spyOn(events, 'getOne').mockImplementation((async (id: string) => {
    const e = s.events ?? EVENTS
    if (e instanceof Error) throw e
    if (!e[id]) throw apiError(404, "The requested resource wasn't found.")
    return structuredClone(e[id])
  }) as never)
  const create = vi.spyOn(events, 'create').mockImplementation((async (body: Item) => ({ ...event('new', String(body.title)), ...body })) as never)
  const update = vi.spyOn(events, 'update').mockImplementation((async (id: string, body: Item) => ({ ...EVENTS[id], ...body })) as never)
  const remove = vi.spyOn(events, 'delete').mockResolvedValue(true as never)
  const exceptions = vi.spyOn(pb.collection('calendar_exceptions'), 'getFullList').mockImplementation((async () => structuredClone(s.exceptions ?? [])) as never)
  return { send, getOne, create, update, remove, exceptions }
}

const occurrenceCalls = (send: Parameters<typeof hubCalls>[0]) =>
  hubCalls(send).map(([path]) => String(path)).filter((p) => p.includes('/occurrences?'))
const actionCalls = (send: Parameters<typeof hubCalls>[0]) =>
  hubCalls(send).filter(([path]) => /\/events\//.test(String(path))) as [string, { method?: string; body?: Record<string, unknown> }][]
const sheet = () => screen.getByRole('dialog')
const click = (name: string | RegExp, within_: HTMLElement = document.body) => fireEvent.click(within(within_).getByRole('button', { name }))
const change = (label: string | RegExp, value: string) => fireEvent.change(within(sheet()).getByLabelText(label), { target: { value } })

beforeEach(() => {
  vi.useFakeTimers({ toFake: ['Date'] })
  // Tuesday 1 Dec 2026, 11:00 in Madrid.
  vi.setSystemTime(new Date('2026-12-01T10:00:00Z'))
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
  it('Calendario está registrado con su manifiesto', () => {
    const m = modules.find((x) => x.id === 'calendar')
    expect(m).toMatchObject({ name: 'Calendario', icon: '📅', navOrder: 50, dependencies: [] })
    expect(m?.Widget).toBeDefined()
    expect(m?.description).toBeTruthy()
  })

  it('las claves de caché van bajo la casa', () => {
    expect(occurrencesKey('h1', '2026-12-01', '2026-12-02').slice(0, 3)).toEqual(['household', 'h1', 'calendar'])
    expect(eventKey('h2', 'e1').slice(0, 3)).toEqual(['household', 'h2', 'calendar'])
  })
})

describe('Mes', () => {
  it('cuadrícula de 6 semanas desde el lunes, hoy marcado y puntos con texto accesible', async () => {
    const { send } = setup()
    renderApp('/h/h1/calendar')
    expect(await screen.findByRole('heading', { level: 1, name: 'Calendario' })).toBeInTheDocument()
    expect(await screen.findByRole('heading', { name: 'diciembre de 2026' })).toBeInTheDocument()
    const today = await screen.findByRole('button', { name: 'martes, 1 de diciembre: 3 eventos (hoy)' })
    expect(today).toHaveAttribute('aria-current', 'date')
    expect(today).toHaveAttribute('aria-pressed', 'true')
    expect(today.className).toContain('min-h-11')
    expect(screen.getByRole('button', { name: 'jueves, 3 de diciembre: 1 evento' })).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'domingo, 6 de diciembre: 1 evento' })).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'miércoles, 30 de diciembre: sin eventos' })).toBeInTheDocument()
    expect(occurrenceCalls(send)[0]).toBe('/api/m/calendar/households/h1/occurrences?from=2026-11-30&to=2027-01-10')

    const list = screen.getByRole('list', { name: 'Eventos del martes, 1 de diciembre' })
    const rows = within(list).getAllByRole('listitem')
    expect(rows.map((r) => r.textContent)).toEqual([
      expect.stringContaining('Cumpleaños de Luis'), expect.stringContaining('Desayuno'), expect.stringContaining('Médico'),
    ])
    expect(rows[0]).toHaveTextContent('Todo el día')
    expect(rows[2]).toHaveTextContent('11:30 – 12:30')
    expect(rows[2]).toHaveTextContent('Centro de salud')
  })

  it('elegir otro día muestra su lista; un día sin nada dice «Nada este día»', async () => {
    setup()
    renderApp('/h/h1/calendar')
    fireEvent.click(await screen.findByRole('button', { name: /^domingo, 6 de diciembre/ }))
    const list = screen.getByRole('list', { name: 'Eventos del domingo, 6 de diciembre' })
    expect(within(list).getByText('Viaje')).toBeInTheDocument()
    expect(within(list).getByText('Hasta el lunes, 7 de diciembre')).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: /^miércoles, 9 de diciembre/ }))
    expect(screen.getByText('Nada este día')).toBeInTheDocument()
  })

  it('hasta 3 puntos por día y «+N»', async () => {
    setup({ items: ['a', 'b', 'c', 'd', 'e'].map((x) => occ(x, `Evento ${x}`, '2026-12-10')) })
    renderApp('/h/h1/calendar')
    const day = await screen.findByRole('button', { name: 'jueves, 10 de diciembre: 5 eventos' })
    expect(within(day).getByText('+2')).toBeInTheDocument()
  })

  it('mes anterior, siguiente y «Hoy» piden su rango', async () => {
    const { send } = setup()
    renderApp('/h/h1/calendar')
    await screen.findByRole('heading', { name: 'diciembre de 2026' })
    click('Mes anterior')
    expect(await screen.findByRole('heading', { name: 'noviembre de 2026' })).toBeInTheDocument()
    await waitFor(() => expect(occurrenceCalls(send)).toContain('/api/m/calendar/households/h1/occurrences?from=2026-10-26&to=2026-12-06'))
    click('Mes siguiente')
    click('Mes siguiente')
    expect(await screen.findByRole('heading', { name: 'enero de 2027' })).toBeInTheDocument()
    click('Hoy')
    expect(await screen.findByRole('heading', { name: 'diciembre de 2026' })).toBeInTheDocument()
  })

  it('carga: «Cargando calendario…»', async () => {
    const { send } = setup()
    const original = send.getMockImplementation()!
    send.mockImplementation(((path: string, o: unknown) => (String(path).includes('/occurrences?') ? new Promise(() => {}) : original(path, o as never))) as never)
    renderApp('/h/h1/calendar')
    expect(await screen.findByText('Cargando calendario…')).toBeInTheDocument()
  })

  it('error esperado con «Reintentar» que recupera', async () => {
    let offline = true
    setup({ items: (from, to) => {
      if (offline) throw apiError(0, 'Failed to fetch')
      return ITEMS.filter((i) => (i.days as string[]).some((d) => d >= from && d <= to))
    } })
    renderApp('/h/h1/calendar')
    expect(await screen.findByText(/No se puede conectar/)).toBeInTheDocument()
    offline = false
    click('Reintentar')
    expect(await screen.findByText('Médico')).toBeInTheDocument()
  })

  it('un 403 dice que ya no hay acceso', async () => {
    setup({ items: apiError(403, 'El módulo no está activo en esta casa.') })
    renderApp('/h/h1/calendar')
    expect(await screen.findByText(/Ya no tienes acceso al calendario de esta casa/)).toBeInTheDocument()
  })

  it('un error inesperado (500) va al ErrorBoundary', async () => {
    setup({ items: apiError(500, 'boom') })
    vi.spyOn(console, 'error').mockImplementation(() => {})
    renderApp('/h/h1/calendar')
    expect(await screen.findByText(/Algo ha fallado|Something went wrong/, {}, { timeout: 4000 })).toBeInTheDocument()
  })
})

describe('Agenda', () => {
  it('próximos 60 días agrupados por día de la casa, con «Ver más»', async () => {
    const { send } = setup()
    renderApp('/h/h1/calendar')
    await screen.findByRole('heading', { name: 'diciembre de 2026' })
    click('Agenda')
    const today = await screen.findByRole('list', { name: 'Hoy' })
    expect(within(today).getAllByRole('listitem')).toHaveLength(3)
    expect(within(screen.getByRole('list', { name: 'Mañana' })).getAllByRole('listitem')).toHaveLength(2)
    expect(screen.getByRole('list', { name: 'jue 3 dic' })).toHaveTextContent('Natación')
    // A trip covers each of its days.
    expect(screen.getByRole('list', { name: 'sáb 5 dic' })).toHaveTextContent('Viaje')
    expect(screen.getByRole('list', { name: 'lun 7 dic' })).toHaveTextContent('Viaje')
    expect(occurrenceCalls(send)).toContain('/api/m/calendar/households/h1/occurrences?from=2026-12-01&to=2027-01-29')
    click('Ver más')
    await waitFor(() => expect(occurrenceCalls(send)).toContain('/api/m/calendar/households/h1/occurrences?from=2027-01-30&to=2027-03-30'))
  })

  it('vacío: «No hay nada previsto» con «Añadir evento»', async () => {
    setup({ items: [] })
    renderApp('/h/h1/calendar')
    await screen.findByRole('heading', { name: 'diciembre de 2026' })
    click('Agenda')
    expect(await screen.findByRole('heading', { name: 'No hay nada previsto' })).toBeInTheDocument()
    click('Añadir evento')
    expect(screen.getByRole('dialog', { name: 'Nuevo evento' })).toBeInTheDocument()
  })

  it('error con «Reintentar»', async () => {
    setup({ items: apiError(0, 'Failed to fetch') })
    renderApp('/h/h1/calendar')
    await screen.findByText(/No se puede conectar/)
    click('Agenda')
    expect(await screen.findByText(/No se puede conectar/)).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Reintentar' })).toBeInTheDocument()
  })
})

describe('zona horaria de la casa distinta de la del navegador', () => {
  it('hoy, los días y las horas son los de la casa', async () => {
    // 12:00 UTC: 13:00 del 1 de diciembre en Madrid (navegador), 01:00 del 2 en Auckland (casa).
    vi.setSystemTime(new Date('2026-12-01T12:00:00Z'))
    const { send, create } = setup({
      households: { h1: casa('h1', 'Casa Kiwi', { timezone: 'Pacific/Auckland' }) },
      items: [occ('k1', 'Clase', '2026-12-02', { start: '2026-12-01 20:00:00.000Z', end: '2026-12-01 21:00:00.000Z' })],
    })
    renderApp('/h/h1/calendar')
    const today = await screen.findByRole('button', { name: 'miércoles, 2 de diciembre: 1 evento (hoy)' })
    expect(today).toHaveAttribute('aria-current', 'date')
    expect(screen.getByRole('list', { name: 'Eventos del miércoles, 2 de diciembre' })).toHaveTextContent('09:00 – 10:00')
    click('Agenda')
    expect(await screen.findByRole('list', { name: 'Hoy' })).toHaveTextContent('Clase')
    expect(occurrenceCalls(send)).toContain('/api/m/calendar/households/h1/occurrences?from=2026-12-02&to=2027-01-30')

    click('Nuevo evento')
    expect(within(sheet()).getByLabelText('Día de inicio')).toHaveValue('2026-12-02')
    change('Título', 'Dentista')
    change('Hora de inicio', '09:30')
    click('Guardar', sheet())
    await waitFor(() => expect(create).toHaveBeenCalled())
    expect(create.mock.calls[0]![0]).toMatchObject({ start: '2026-12-01 20:30:00.000Z', end: '2026-12-01 21:30:00.000Z' })
  })
})

describe('Crear y editar', () => {
  it('con hora: fin por defecto inicio + 1 h, miembros, color y recordatorio; refresca la actividad', async () => {
    const { create } = setup()
    const invalidate = vi.spyOn(queryClient, 'invalidateQueries')
    renderApp('/h/h1/calendar')
    await screen.findByRole('heading', { name: 'diciembre de 2026' })
    click('Nuevo evento')
    expect(screen.getByRole('dialog', { name: 'Nuevo evento' })).toBeInTheDocument()
    // Next whole hour in the household zone, ending an hour later.
    expect(within(sheet()).getByLabelText('Hora de inicio')).toHaveValue('12:00')
    expect(within(sheet()).getByLabelText('Hora de fin')).toHaveValue('13:00')
    expect(within(sheet()).queryByText('Los avisos llegarán cuando la app tenga notificaciones.')).not.toBeInTheDocument()
    change('Título', 'Dentista')
    change('Día de inicio', '2026-12-03')
    change('Hora de inicio', '10:00')
    expect(within(sheet()).getByLabelText('Día de fin')).toHaveValue('2026-12-03')
    expect(within(sheet()).getByLabelText('Hora de fin')).toHaveValue('11:00')
    fireEvent.click(within(sheet()).getByRole('checkbox', { name: 'Luis' }))
    expect(within(sheet()).getByRole('checkbox', { name: 'Tú' })).not.toBeChecked()
    fireEvent.click(within(sheet()).getByRole('radio', { name: 'Verde' }))
    change('Recordatorio', '1h')
    change('Lugar (opcional)', 'Calle Mayor 3')
    click('Guardar', sheet())
    await waitFor(() => expect(create).toHaveBeenCalled())
    expect(create.mock.calls[0]![0]).toEqual({
      household: 'h1', title: 'Dentista', all_day: false, start: '2026-12-03 09:00:00.000Z', end: '2026-12-03 10:00:00.000Z', repeat: 'none',
      repeat_until: '', members: ['u2'], location: 'Calle Mayor 3', notes: '', color: 'green', reminder: '1h',
    })
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument())
    expect(invalidate).toHaveBeenCalledWith({ queryKey: ['household', 'h1', 'activity'] })
    expect(screen.getByText('Evento creado.')).toBeInTheDocument()
  })

  it('todo el día: solo «Sin recordatorio» o «El día antes»; repetición con resumen y aviso del 31', async () => {
    const { create } = setup()
    renderApp('/h/h1/calendar')
    await screen.findByRole('heading', { name: 'diciembre de 2026' })
    click('Nuevo evento')
    change('Recordatorio', '10m')
    fireEvent.click(within(sheet()).getByRole('checkbox', { name: 'Todo el día' }))
    expect(within(sheet()).queryByLabelText('Hora de inicio')).not.toBeInTheDocument()
    const reminder = within(sheet()).getByLabelText('Recordatorio')
    expect(within(reminder).getAllByRole('option').map((o) => o.textContent)).toEqual(['Sin recordatorio', 'El día antes'])
    expect(reminder).toHaveValue('none')
    change('Título', 'Pagar el alquiler')
    change('Primer día', '2026-12-31')
    expect(within(sheet()).getByLabelText('Último día')).toHaveValue('2026-12-31')
    change('Se repite', 'monthly')
    expect(within(sheet()).getByText('Cada mes, el día 31')).toBeInTheDocument()
    expect(within(sheet()).getByText('Los meses que no tengan día 31 se repetirá el último día del mes.')).toBeInTheDocument()
    change('Repetir hasta (opcional)', '2027-06-30')
    expect(within(sheet()).getByText('Cada mes, el día 31, hasta el 30 de junio de 2027')).toBeInTheDocument()
    change('Recordatorio', '1d')
    click('Guardar', sheet())
    await waitFor(() => expect(create).toHaveBeenCalled())
    expect(create.mock.calls[0]![0]).toMatchObject({
      all_day: true, start: '2026-12-31', end: '2026-12-31', repeat: 'monthly', repeat_until: '2027-06-30', reminder: '1d', members: [],
    })
  })

  it('valida en línea y muestra los errores del servidor en la hoja', async () => {
    const { create } = setup()
    create.mockRejectedValueOnce(apiError(400, 'Esta casa ya tiene el máximo de 2000 eventos.'))
    renderApp('/h/h1/calendar')
    await screen.findByRole('heading', { name: 'diciembre de 2026' })
    click('Nuevo evento')
    click('Guardar', sheet())
    expect(within(sheet()).getByText('Escribe el título.')).toBeInTheDocument()
    change('Título', 'Algo')
    change('Hora de fin', '08:00')
    click('Guardar', sheet())
    expect(within(sheet()).getByText('El final no puede ser anterior al inicio.')).toBeInTheDocument()
    expect(create).not.toHaveBeenCalled()
    change('Hora de fin', '13:00')
    click('Guardar', sheet())
    expect(await within(sheet()).findByText('Esta casa ya tiene el máximo de 2000 eventos.')).toBeInTheDocument()
  })
})

describe('Detalle', () => {
  async function openNatacion(s: Setup = {}) {
    const mocks = setup(s)
    renderApp('/h/h1/calendar')
    fireEvent.click(await screen.findByRole('button', { name: /^jueves, 3 de diciembre/ }))
    fireEvent.click(within(screen.getByRole('list', { name: 'Eventos del jueves, 3 de diciembre' })).getByRole('button', { name: /Natación/ }))
    expect(await within(sheet()).findByText('Llevar gorro')).toBeInTheDocument()
    return mocks
  }

  it('todos los datos e implicados: «Tú», nombre y «Antiguo miembro»', async () => {
    await openNatacion()
    const d = sheet()
    expect(screen.getByRole('dialog', { name: 'Natación' })).toBeInTheDocument()
    expect(within(d).getByText('Cada semana, los jueves')).toBeInTheDocument()
    expect(within(d).getByText('17:00 – 18:00')).toBeInTheDocument()
    const who = within(d).getByRole('list', { name: 'Quién' })
    expect(within(who).getAllByRole('listitem').map((li) => li.textContent)).toEqual([
      expect.stringContaining('Tú'), expect.stringContaining('Luis'), expect.stringContaining('Antiguo miembro'),
    ])
    expect(within(d).getByText('Turquesa')).toBeInTheDocument()
  })

  it('sin implicados es de «Toda la casa»; carga y evento borrado', async () => {
    const { getOne } = setup()
    let resolve: (v: unknown) => void = () => {}
    getOne.mockImplementationOnce((() => new Promise((r) => { resolve = r })) as never)
    renderApp('/h/h1/calendar')
    fireEvent.click(await screen.findByRole('button', { name: /^sábado, 5 de diciembre/ }))
    fireEvent.click(within(screen.getByRole('list', { name: 'Eventos del sábado, 5 de diciembre' })).getByRole('button', { name: /Viaje/ }))
    expect(within(sheet()).getByText('Cargando evento…')).toBeInTheDocument()
    resolve(EVENTS.e4)
    expect(await within(sheet()).findByText('Toda la casa')).toBeInTheDocument()
    fireEvent.click(within(sheet()).getByRole('button', { name: 'Cerrar' }))

    // Deleted by someone else meanwhile (the records API answers 404).
    fireEvent.click(screen.getByRole('button', { name: /^miércoles, 2 de diciembre/ }))
    fireEvent.click(within(screen.getByRole('list', { name: 'Eventos del miércoles, 2 de diciembre' })).getByRole('button', { name: /Reunión del cole/ }))
    expect(await within(sheet()).findByText('Este evento ya no existe.')).toBeInTheDocument()
  })

  it('editar «Solo este día» guarda la aparición por su ruta', async () => {
    const { send, update } = await openNatacion()
    click('Editar', sheet())
    click('Solo este día', sheet())
    expect(screen.getByRole('dialog', { name: 'Editar este día' })).toBeInTheDocument()
    expect(within(sheet()).queryByLabelText('Se repite')).not.toBeInTheDocument()
    expect(within(sheet()).getByLabelText('Notas (opcional)')).toHaveValue('Llevar gorro')
    change('Título', 'Natación (piscina cubierta)')
    click('Guardar cambios', sheet())
    await waitFor(() => expect(actionCalls(send)).toHaveLength(1))
    const [path, options] = actionCalls(send)[0]!
    expect(path).toBe('/api/m/calendar/households/h1/events/e3/occurrences/2026-12-03')
    expect(options.method).toBe('PUT')
    expect(options.body).toMatchObject({ title: 'Natación (piscina cubierta)', start: '2026-12-03 16:00:00.000Z', end: '2026-12-03 17:00:00.000Z', notes: 'Llevar gorro' })
    expect(update).not.toHaveBeenCalled()
  })

  it('editar «Todos los días» cambiando la hora avisa de los días sueltos que se pierden', async () => {
    const { update } = await openNatacion({ exceptions: [{ id: 'x1', kind: 'modified' }, { id: 'x2', kind: 'cancelled' }] })
    click('Editar', sheet())
    click('Todos los días', sheet())
    expect(screen.getByRole('dialog', { name: 'Editar todos los días' })).toBeInTheDocument()
    expect(within(sheet()).getByLabelText('Se repite')).toHaveValue('weekly')
    change('Título', 'Natación del cole')
    expect(within(sheet()).queryByText(/Se perderán/)).not.toBeInTheDocument()
    change('Hora de inicio', '18:00')
    expect(await within(sheet()).findByText(/Se perderán los cambios hechos a 2 días sueltos\./)).toBeInTheDocument()
    expect(within(sheet()).getByText(/Los días borrados volverán a aparecer\./)).toBeInTheDocument()
    click('Guardar y perder esos cambios', sheet())
    await waitFor(() => expect(update).toHaveBeenCalled())
    expect(update.mock.calls[0]![0]).toBe('e3')
    expect(update.mock.calls[0]![1]).toMatchObject({
      title: 'Natación del cole', start: '2026-12-03 17:00:00.000Z', end: '2026-12-03 18:00:00.000Z', repeat: 'weekly',
    })
  })

  it('borrar «Solo este día» y «Todos los días» con confirmación', async () => {
    const { send, remove } = await openNatacion()
    click('Borrar', sheet())
    expect(within(sheet()).getByText('¿Qué quieres borrar?')).toBeInTheDocument()
    click('Solo este día', sheet())
    await waitFor(() => expect(actionCalls(send)).toHaveLength(1))
    expect(actionCalls(send)[0]![0]).toBe('/api/m/calendar/households/h1/events/e3/occurrences/2026-12-03')
    expect(actionCalls(send)[0]![1].method).toBe('DELETE')
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument())

    fireEvent.click(within(screen.getByRole('list', { name: 'Eventos del jueves, 3 de diciembre' })).getByRole('button', { name: /Natación/ }))
    await within(sheet()).findByText('Llevar gorro')
    click('Borrar', sheet())
    click('Todos los días', sheet())
    await waitFor(() => expect(remove).toHaveBeenCalledWith('e3'))
  })

  it('un evento sin repetición se edita y se borra directamente, con confirmación', async () => {
    const { update, remove } = setup()
    renderApp('/h/h1/calendar')
    fireEvent.click(await screen.findByRole('button', { name: /Médico/ }))
    await within(sheet()).findByText('1 hora antes')
    click('Editar', sheet())
    expect(screen.getByRole('dialog', { name: 'Editar evento' })).toBeInTheDocument()
    change('Título', 'Médico de cabecera')
    click('Guardar cambios', sheet())
    await waitFor(() => expect(update).toHaveBeenCalledWith('e1', expect.objectContaining({ title: 'Médico de cabecera' })))

    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument())
    fireEvent.click(screen.getByRole('button', { name: /Médico/ }))
    await within(sheet()).findByText('1 hora antes')
    click('Borrar', sheet())
    expect(within(sheet()).getByText('¿Borrar «Médico»?')).toBeInTheDocument()
    click('Sí, borrar', sheet())
    await waitFor(() => expect(remove).toHaveBeenCalledWith('e1'))
  })
})

describe('casas', () => {
  it('al cambiar de casa no se mezclan datos', async () => {
    setup({
      modules: { h1: [moduleItem('calendar', true)], h2: [moduleItem('calendar', true)] },
      households: { h1: casa('h1', 'Casa Pérez'), h2: casa('h2', 'Casa Playa') },
      items: (_from, _to, path) => [occ('x', path.includes('/h2/') ? 'Evento de la playa' : 'Evento de Pérez', '2026-12-01')],
    })
    const router = renderApp('/h/h1/calendar')
    await screen.findByText('Evento de Pérez')
    await router.navigate({ to: '/h/$householdId/$moduleId', params: { householdId: 'h2', moduleId: 'calendar' } })
    expect(await screen.findByText('Evento de la playa')).toBeInTheDocument()
    expect(screen.queryByText('Evento de Pérez')).not.toBeInTheDocument()
  })
})

describe('widget del panel', () => {
  it('hoy y mañana sin terminar, máx. 3, todo el día primero', async () => {
    const { send } = setup()
    renderApp('/h/h1')
    const list = await screen.findByRole('list', { name: 'Próximos eventos' })
    const rows = within(list).getAllByRole('listitem')
    expect(rows).toHaveLength(3)
    expect(rows[0]).toHaveTextContent('Cumpleaños de Luis')
    expect(rows[0]).toHaveTextContent('Hoy · Todo el día')
    expect(rows[1]).toHaveTextContent('Médico')
    expect(rows[1]).toHaveTextContent('Hoy · 11:30')
    expect(rows[2]).toHaveTextContent('Reunión del cole')
    expect(rows[2]).toHaveTextContent('Mañana · 16:00')
    expect(screen.queryByText('Desayuno')).not.toBeInTheDocument()
    expect(occurrenceCalls(send)).toContain('/api/m/calendar/households/h1/occurrences?from=2026-12-01&to=2026-12-02')
    expect(screen.getByRole('link', { name: 'Ver calendario' })).toBeInTheDocument()
    click('Añadir evento')
    expect(screen.getByRole('dialog', { name: 'Nuevo evento' })).toBeInTheDocument()
  })

  it('vacío: «Nada hoy ni mañana.»', async () => {
    setup({ items: [] })
    renderApp('/h/h1')
    expect(await screen.findByText('Nada hoy ni mañana.')).toBeInTheDocument()
  })

  it('carga y error con «Reintentar»', async () => {
    setup({ items: apiError(0, 'Failed to fetch') })
    renderApp('/h/h1')
    expect(await screen.findByText(/No se puede conectar/)).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Reintentar' })).toBeInTheDocument()
  })

  it('un error inesperado (500) va al ErrorBoundary del widget', async () => {
    setup({ items: apiError(500, 'boom') })
    vi.spyOn(console, 'error').mockImplementation(() => {})
    renderApp('/h/h1')
    expect(await screen.findByText('No se ha podido mostrar «Calendario».', {}, { timeout: 4000 })).toBeInTheDocument()
  })
})
