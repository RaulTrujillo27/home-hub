import 'fake-indexeddb/auto'
import Dexie from 'dexie'
import { act, cleanup, fireEvent, screen, waitFor, within } from '@testing-library/react'
import { logout } from '../../core/auth/session'
import { pb } from '../../lib/pb'
import { queryClient } from '../../lib/queryClient'
import { apiError, mockActivity, mockHubSend, moduleItem, renderApp, signIn } from '../../test/utils'
import { calendarDbName, readRange, readRecord } from './offline'

// Read-only offline (spec #131 §9) with the app open: what was already seen is read from Dexie.
const casa = { id: 'h1', collectionId: 'c', collectionName: 'households', name: 'Casa Pérez', icon: '🏡', timezone: 'Europe/Madrid', currency: 'EUR' }
const ana = { id: 'u1', email: 'ana@example.com', name: 'Ana' }

type Item = Record<string, unknown>
const occ = (event: string, title: string, day: string, extra: Item = {}): Item => ({
  event, day, start: `${day} 10:30:00.000Z`, end: `${day} 11:30:00.000Z`, all_day: false, title, color: 'blue', members: [], location: '',
  has_notes: false, reminder: 'none', recurring: false, exception: '', days: [day], ...extra,
})
const ITEMS = [occ('e1', 'Médico', '2026-12-01'), occ('e2', 'Reunión del cole', '2026-12-02')]
const EVENT = {
  id: 'e1', collectionName: 'calendar_events', household: 'h1', title: 'Médico', all_day: false, start: '2026-12-01 10:30:00.000Z',
  end: '2026-12-01 11:30:00.000Z', repeat: 'none', repeat_until: '', members: [], location: '', notes: 'Llevar la tarjeta', color: 'blue',
  reminder: 'none', created_by: 'u1', updated_by: 'u1',
}

let online = true
/** What the server answers to GET /occurrences: data, a network failure or a 403. */
let server: 'up' | 'down' | 'forbidden' = 'up'
const NETWORK = () => apiError(0, 'Failed to fetch')

function setup() {
  signIn(ana)
  vi.spyOn(pb.collection('memberships'), 'getFullList').mockResolvedValue([
    { id: 'm1', user: 'u1', household: 'h1', role: 'member', nickname: '', relation: '', color: '#2563EB', expand: { user: ana } },
  ] as never)
  vi.spyOn(pb.collection('households'), 'getOne').mockResolvedValue(casa as never)
  mockActivity()
  mockHubSend({ h1: [moduleItem('calendar', true)] }, (path: string) => {
    if (!path.includes('/occurrences?')) return null
    if (server === 'down') throw NETWORK()
    if (server === 'forbidden') throw apiError(403, 'El módulo no está activo en esta casa.')
    const q = new URLSearchParams(path.split('?')[1])
    const from = q.get('from')!
    const to = q.get('to')!
    const items = ITEMS.filter((i) => (i.days as string[]).some((d) => d >= from && d <= to))
    return { from, to, today: '2026-12-01', timezone: 'Europe/Madrid', truncated: false, items: structuredClone(items) }
  })
  vi.spyOn(pb.collection('calendar_events'), 'getOne').mockImplementation((async () => {
    if (server === 'down') throw NETWORK()
    return structuredClone(EVENT)
  }) as never)
}

function setOnline(value: boolean) {
  online = value
  server = value ? 'up' : 'down'
  act(() => {
    window.dispatchEvent(new Event(value ? 'online' : 'offline'))
  })
}

/** Closes the screens and forgets the in-memory cache: only Dexie remains (the app is still open). */
function reopen(path: string, minutesLater = 0) {
  cleanup()
  queryClient.clear()
  vi.setSystemTime(Date.now() + minutesLater * 60_000)
  renderApp(path)
}

const MONTH = ['2026-11-30', '2027-01-10'] as const
const savedMonth = () => vi.waitFor(async () => expect(await readRange('u1', 'h1', ...MONTH)).not.toBeNull())
const notice = () => screen.findByText('Sin conexión · solo lectura')

beforeEach(() => {
  online = true
  server = 'up'
  vi.spyOn(navigator, 'onLine', 'get').mockImplementation(() => online)
  vi.useFakeTimers({ toFake: ['Date'] })
  vi.setSystemTime(new Date('2026-12-01T10:00:00Z'))
})

afterEach(async () => {
  cleanup()
  vi.useRealTimers()
  vi.restoreAllMocks()
  pb.authStore.clear()
  queryClient.clear()
  localStorage.clear()
  for (const name of await Dexie.getDatabaseNames()) await Dexie.delete(name)
})

describe('Mes sin conexión', () => {
  it('al perder la red con la app abierta se queda visible en solo lectura', async () => {
    setup()
    renderApp('/h/h1/calendar')
    expect(await screen.findByText('Médico')).toBeInTheDocument()
    expect(screen.queryByText('Sin conexión · solo lectura')).not.toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Nuevo evento' })).toBeEnabled()
    setOnline(false)
    expect(await notice()).toBeInTheDocument()
    expect(screen.getByText('Médico')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Nuevo evento' })).toBeDisabled()
    setOnline(true)
    await waitFor(() => expect(screen.queryByText('Sin conexión · solo lectura')).not.toBeInTheDocument())
    expect(screen.getByRole('button', { name: 'Nuevo evento' })).toBeEnabled()
  })

  it('lo ya visto se lee de Dexie con «Datos de hace X»; lo no visto da el error de siempre', async () => {
    setup()
    renderApp('/h/h1/calendar')
    await screen.findByText('Médico')
    await savedMonth()
    setOnline(false)
    reopen('/h/h1/calendar', 5)
    expect(await screen.findByText('Médico')).toBeInTheDocument()
    expect(await notice()).toBeInTheDocument()
    expect(screen.getByText(/Datos de hace 5 minutos/)).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Nuevo evento' })).toBeDisabled()
    fireEvent.click(screen.getByRole('button', { name: 'Mes siguiente' }))
    expect(await screen.findByText(/No se puede conectar/)).toBeInTheDocument()
  })

  it('al volver la red se pide otra vez al servidor y se quita el aviso', async () => {
    setup()
    renderApp('/h/h1/calendar')
    await screen.findByText('Médico')
    await savedMonth()
    setOnline(false)
    reopen('/h/h1/calendar', 5)
    await notice()
    setOnline(true)
    await waitFor(() => expect(screen.queryByText('Sin conexión · solo lectura')).not.toBeInTheDocument())
    expect(screen.getByText('Médico')).toBeInTheDocument()
  })
})

describe('Agenda, detalle y widget sin conexión', () => {
  it('Agenda ya vista', async () => {
    setup()
    renderApp('/h/h1/calendar')
    await screen.findByText('Médico')
    fireEvent.click(screen.getByRole('button', { name: 'Agenda' }))
    expect(await screen.findByRole('list', { name: 'Hoy' })).toBeInTheDocument()
    await vi.waitFor(async () => expect(await readRange('u1', 'h1', '2026-12-01', '2027-01-29')).not.toBeNull())
    await savedMonth()
    setOnline(false)
    // Within the hour of the test session token.
    reopen('/h/h1/calendar', 50)
    await screen.findByText('Médico')
    fireEvent.click(screen.getByRole('button', { name: 'Agenda' }))
    const today = await screen.findByRole('list', { name: 'Hoy' })
    expect(today).toHaveTextContent('Médico')
    expect(await notice()).toBeInTheDocument()
    expect(screen.getByText(/Datos de hace 50 minutos/)).toBeInTheDocument()
  })

  it('detalle ya abierto: se lee de Dexie y «Editar» y «Borrar» están desactivados', async () => {
    setup()
    renderApp('/h/h1/calendar')
    fireEvent.click(await screen.findByRole('button', { name: /Médico/ }))
    expect(await screen.findByText('Llevar la tarjeta')).toBeInTheDocument()
    await vi.waitFor(async () => expect(await readRecord('u1', 'h1', 'event', 'e1')).not.toBeNull())
    await savedMonth()
    setOnline(false)
    reopen('/h/h1/calendar', 5)
    fireEvent.click(await screen.findByRole('button', { name: /Médico/ }))
    const d = screen.getByRole('dialog')
    expect(await within(d).findByText('Llevar la tarjeta')).toBeInTheDocument()
    expect(within(d).getByText('Sin conexión · solo lectura')).toBeInTheDocument()
    expect(within(d).getByRole('button', { name: 'Editar' })).toBeDisabled()
    expect(within(d).getByRole('button', { name: 'Borrar' })).toBeDisabled()
  })

  it('widget del panel: sale del mes ya visto, con «Añadir evento» desactivado', async () => {
    setup()
    renderApp('/h/h1/calendar')
    await screen.findByText('Médico')
    await savedMonth()
    setOnline(false)
    reopen('/h/h1', 2)
    const list = await screen.findByRole('list', { name: 'Próximos eventos' })
    expect(list).toHaveTextContent('Médico')
    expect(list).toHaveTextContent('Reunión del cole')
    expect(await notice()).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Añadir evento' })).toBeDisabled()
  })
})

describe('borrado de la copia', () => {
  it('un 403 borra la base de esa casa', async () => {
    setup()
    renderApp('/h/h1/calendar')
    await screen.findByText('Médico')
    await savedMonth()
    expect(await Dexie.getDatabaseNames()).toContain(calendarDbName('u1', 'h1'))
    server = 'forbidden'
    reopen('/h/h1/calendar')
    expect(await screen.findByText(/Ya no tienes acceso al calendario de esta casa/)).toBeInTheDocument()
    await vi.waitFor(async () => expect(await Dexie.getDatabaseNames()).not.toContain(calendarDbName('u1', 'h1')))
  })

  it('cerrar sesión borra la base', async () => {
    setup()
    renderApp('/h/h1/calendar')
    await screen.findByText('Médico')
    await savedMonth()
    await logout()
    await vi.waitFor(async () => expect(await Dexie.getDatabaseNames()).not.toContain(calendarDbName('u1', 'h1')))
  })
})
