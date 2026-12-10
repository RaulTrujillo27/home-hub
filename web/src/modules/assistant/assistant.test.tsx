import { cleanup, fireEvent, screen, waitFor, within } from '@testing-library/react'
import { ClientResponseError } from 'pocketbase'
import { pb } from '../../lib/pb'
import { queryClient } from '../../lib/queryClient'
import { apiError, hubCalls, mockActivity, mockHubSend, moduleItem, renderApp, signIn } from '../../test/utils'
import { modules } from '../index'
import type { Card, Proposal, Status } from './api'
import { details, forConfirm, problem } from './cards'

const casa = { id: 'h1', collectionId: 'c', collectionName: 'households', name: 'Casa Pérez', icon: '🏡', timezone: 'Europe/Madrid', currency: 'EUR' }
const ana = { id: 'u1', email: 'ana@example.com', name: 'Ana' }
const luis = { id: 'u2', name: 'Luis' }
const TEXT = 'compra leche, el martes dentista a las 17 y que Luis saque la basura los jueves'

const PROPOSAL: Proposal = {
  items: [
    { kind: 'shopping', name: 'Leche', quantity: 2, unit: 'l' },
    { kind: 'event', title: 'Dentista', day: '2026-12-08', time: '17:00', repeat: 'none' },
    { kind: 'chore', title: 'Sacar la basura', repeat: 'weekdays', weekdays: ['thu'], people: ['u2'] },
  ],
  not_understood: [{ text: 'llamar al fontanero', reason: 'No sé qué hacer con esto.' }],
}
const STATUS: Status = { available: true, busy: false, modules: ['shopping', 'calendar', 'chores'] }

type Opts = { body?: Record<string, unknown>; signal?: AbortSignal }
type Handler = (path: string, o: Opts) => unknown
type Setup = { status?: Status | Error; propose?: unknown | Error | Handler; confirm?: unknown | Error | Handler; onlyAssistant?: boolean }

const answer = (v: unknown, path: string, o: Opts) => {
  if (v instanceof Error) throw v
  return typeof v === 'function' ? (v as Handler)(path, o) : structuredClone(v)
}

function setup(s: Setup = {}) {
  signIn(ana)
  vi.spyOn(pb.collection('memberships'), 'getFullList').mockResolvedValue([
    { id: 'm1', user: 'u1', household: 'h1', role: 'member', nickname: '', relation: '', color: '#2563EB', expand: { user: ana } },
    { id: 'm2', user: 'u2', household: 'h1', role: 'member', nickname: '', relation: '', color: '#FDE68A', expand: { user: luis } },
  ] as never)
  vi.spyOn(pb.collection('households'), 'getOne').mockResolvedValue(casa as never)
  mockActivity()
  const mods = [moduleItem('assistant', true), ...(s.onlyAssistant ? [] : [moduleItem('shopping', true), moduleItem('calendar', true), moduleItem('chores', true)])]
  return mockHubSend({ h1: mods }, (path: string, o: Opts = {}) => {
    if (path.endsWith('/status')) return answer(s.status ?? STATUS, path, o)
    if (path.endsWith('/propose')) return answer(s.propose ?? PROPOSAL, path, o)
    if (path.endsWith('/confirm')) {
      return answer(s.confirm ?? { created: [
        { kind: 'shopping', id: 'i1', link: '/h/h1/shopping' },
        { kind: 'event', id: 'e1', link: '/h/h1/calendar' },
      ] }, path, o)
    }
    return {}
  })
}

const calls = (send: ReturnType<typeof setup>, end: string) =>
  hubCalls(send).filter(([path]) => String(path).endsWith(end)) as [string, Opts][]
const textbox = () => screen.getByRole('textbox', { name: '¿Qué hay que apuntar?' })

async function openPage() {
  renderApp('/h/h1/assistant')
  expect(await screen.findByRole('heading', { level: 1, name: 'Asistente' })).toBeInTheDocument()
}

async function proposeText(text = TEXT) {
  fireEvent.change(textbox(), { target: { value: text } })
  fireEvent.click(screen.getByRole('button', { name: 'Proponer' }))
}

const cards = () => within(screen.getByRole('list', { name: 'Propuestas' })).getAllByRole('listitem')

beforeEach(() => {
  Object.defineProperty(navigator, 'onLine', { configurable: true, value: true })
})

afterEach(() => {
  cleanup()
  vi.restoreAllMocks()
  pb.authStore.clear()
  queryClient.clear()
  localStorage.clear()
})

describe('registro', () => {
  it('Asistente está registrado con dependencias opcionales y widget', () => {
    const m = modules.find((x) => x.id === 'assistant')
    expect(m).toMatchObject({ name: 'Asistente', dependencies: [], optionalDependencies: ['shopping', 'calendar', 'chores'] })
    expect(m?.Widget).toBeDefined()
    expect(m?.description).toBeTruthy()
    const ids = modules.map((x) => x.id)
    for (const dep of m!.optionalDependencies!) expect(ids).toContain(dep)
  })
})

describe('lógica de tarjetas', () => {
  const name = (id: string) => (id === 'u2' ? 'Luis' : 'Ana')

  it('resume cada tarjeta en español', () => {
    expect(details(PROPOSAL.items[0]!, name)).toEqual(['2 l'])
    expect(details(PROPOSAL.items[1]!, name)).toEqual(['martes, 8 de diciembre', '17:00', 'toda la casa'])
    expect(details(PROPOSAL.items[2]!, name)).toEqual(['los jueves', 'Luis'])
    expect(details({ kind: 'event', title: 'Cena', ask_who: true }, name)).toEqual(['Falta el día', 'todo el día', '¿Quién?'])
    expect(details({ kind: 'chore', title: 'Tender', repeat: 'once' }, name)).toEqual(['sin fecha', 'cualquiera'])
  })

  it('pide lo que falta antes de guardar', () => {
    expect(problem({ kind: 'event', title: 'Dentista' })).toBe('Elige el día.')
    expect(problem({ kind: 'shopping', name: '  ' })).toBe('Falta el nombre.')
    expect(problem({ kind: 'chore', title: 'x'.repeat(61) })).toBe('El nombre no puede tener más de 60 caracteres.')
    expect(problem({ kind: 'chore', title: 'Regar', repeat: 'weekdays', weekdays: [] })).toBe('Elige al menos un día de la semana.')
    expect(problem(PROPOSAL.items[1]!)).toBeNull()
  })

  it('a confirm solo van los campos de su tipo y repetición, sin «ask_who»', () => {
    const chore: Card = { kind: 'chore', title: ' Regar ', repeat: 'every_days', interval_days: 3, weekdays: ['mon'], month_day: 4, ask_who: true }
    expect(forConfirm({ ...chore, key: 'k' })).toEqual({ kind: 'chore', title: 'Regar', repeat: 'every_days', interval_days: 3 })
    expect(forConfirm({ kind: 'shopping', name: 'Pan', quantity: 0, unit: '', key: 'k' })).toEqual({ kind: 'shopping', name: 'Pan' })
  })
})

describe('pantalla', () => {
  it('inicial: caja con ejemplos de los módulos activos; un ejemplo rellena la caja', async () => {
    setup({ status: { ...STATUS, modules: ['shopping', 'chores'] } })
    await openPage()
    expect(textbox()).toHaveValue('')
    expect(screen.getByRole('button', { name: 'Proponer' })).toBeDisabled()
    const examples = await screen.findByRole('list', { name: 'Ejemplos' })
    expect(within(examples).queryByText(/dentista/)).not.toBeInTheDocument()
    const example = within(examples).getAllByRole('button')[0]!
    expect(example.className).toContain('min-h-11')
    fireEvent.click(example)
    expect(textbox()).not.toHaveValue('')
  })

  it('propuesta: tarjetas por destino y nada guardado hasta «Guardar todo»', async () => {
    const send = setup()
    await openPage()
    await proposeText()
    const list = await screen.findByRole('list', { name: 'Propuestas' })
    expect(within(list).getAllByRole('listitem')).toHaveLength(3)
    expect(cards()[0]).toHaveTextContent('Compra')
    expect(cards()[0]).toHaveTextContent('Leche')
    expect(cards()[1]).toHaveTextContent('martes, 8 de diciembre')
    expect(cards()[2]).toHaveTextContent('Luis')
    expect(screen.getByText(/llamar al fontanero/)).toBeInTheDocument()
    expect(calls(send, '/propose')[0]![1].body).toEqual({ text: TEXT })
    expect(calls(send, '/confirm')).toHaveLength(0)
    expect(screen.getByRole('status', { name: 'Estado del asistente' })).toHaveTextContent('Hay 3 cosas para revisar.')
  })

  it('corregir y quitar tarjetas; «Guardar todo» manda lo que queda y limpia la propuesta', async () => {
    const send = setup()
    await openPage()
    await proposeText()
    await screen.findByRole('list', { name: 'Propuestas' })

    fireEvent.click(within(cards()[0]!).getByRole('button', { name: 'Corregir: Leche' }))
    const name = within(cards()[0]!).getByLabelText('Producto')
    fireEvent.change(name, { target: { value: 'Leche sin lactosa' } })
    fireEvent.change(within(cards()[0]!).getByLabelText('Cantidad'), { target: { value: '3' } })

    fireEvent.click(within(cards()[1]!).getByRole('button', { name: 'Corregir: Dentista' }))
    fireEvent.change(within(cards()[1]!).getByLabelText('Hora (vacía = todo el día)'), { target: { value: '18:30' } })
    fireEvent.click(within(cards()[1]!).getByRole('checkbox', { name: 'Ana' }))

    const remove = within(cards()[2]!).getByRole('button', { name: 'Quitar: Sacar la basura' })
    expect(remove.className).toContain('min-h-11')
    fireEvent.click(remove)
    expect(cards()).toHaveLength(2)

    fireEvent.click(screen.getByRole('button', { name: 'Guardar todo' }))
    expect(await screen.findByRole('heading', { name: 'Guardado' })).toBeInTheDocument()
    expect(calls(send, '/confirm')[0]![1].body).toEqual({ items: [
      { kind: 'shopping', name: 'Leche sin lactosa', quantity: 3, unit: 'l' },
      { kind: 'event', title: 'Dentista', repeat: 'none', day: '2026-12-08', time: '18:30', people: ['u1'] },
    ] })
    expect(screen.queryByRole('list', { name: 'Propuestas' })).not.toBeInTheDocument()
    expect(screen.getByRole('link', { name: 'Ver la compra' })).toHaveAttribute('href', '/h/h1/shopping')
    expect(screen.getByRole('link', { name: 'Ver el calendario' })).toHaveAttribute('href', '/h/h1/calendar')
    expect(textbox()).toHaveValue('')
  })

  it('con 0 tarjetas «Guardar todo» se desactiva', async () => {
    setup({ propose: { items: [PROPOSAL.items[0]], not_understood: [] } })
    await openPage()
    await proposeText('compra leche')
    await screen.findByRole('list', { name: 'Propuestas' })
    fireEvent.click(screen.getByRole('button', { name: 'Quitar: Leche' }))
    expect(screen.getByRole('button', { name: 'Guardar todo' })).toBeDisabled()
  })

  it('«¿Quién?» y el día que falta se piden en la tarjeta sin llamar al servidor', async () => {
    const send = setup({ propose: { items: [{ kind: 'event', title: 'Cena', repeat: 'none', ask_who: true }], not_understood: [] } })
    await openPage()
    await proposeText('cena con Pepe')
    await screen.findByRole('list', { name: 'Propuestas' })
    expect(cards()[0]).toHaveTextContent('¿Quién?')
    fireEvent.click(screen.getByRole('button', { name: 'Guardar todo' }))
    expect(await within(cards()[0]!).findByRole('alert')).toHaveTextContent('Elige el día.')
    expect(calls(send, '/confirm')).toHaveLength(0)
  })

  it('un error de validación de confirm se muestra en la tarjeta afectada', async () => {
    setup({ confirm: apiError(400, 'Tarjeta 2: Esa persona no es de esta casa.', { index: 1 }) })
    await openPage()
    await proposeText()
    await screen.findByRole('list', { name: 'Propuestas' })
    fireEvent.click(screen.getByRole('button', { name: 'Guardar todo' }))
    expect(await within(cards()[1]!).findByRole('alert')).toHaveTextContent('Esa persona no es de esta casa.')
    expect(within(cards()[0]!).queryByRole('alert')).not.toBeInTheDocument()
    expect(cards()).toHaveLength(3)
  })

  it('pensando: progreso y «Cancelar» vuelve al texto sin perderlo', async () => {
    setup({
      propose: (_: string, o: Opts) => new Promise((_resolve, reject) => {
        o.signal?.addEventListener('abort', () => reject(new ClientResponseError({ isAbort: true })))
      }),
    })
    await openPage()
    await proposeText()
    expect(await screen.findByRole('progressbar', { name: 'Pensando…' })).toBeInTheDocument()
    expect(screen.getByRole('status', { name: 'Estado del asistente' })).toHaveTextContent('Pensando…')
    expect(screen.getByRole('button', { name: 'Proponer' })).toBeDisabled()
    fireEvent.click(screen.getByRole('button', { name: 'Cancelar' }))
    await waitFor(() => expect(screen.queryByRole('progressbar')).not.toBeInTheDocument())
    expect(textbox()).toHaveValue(TEXT)
    expect(screen.getByRole('status', { name: 'Estado del asistente' })).toHaveTextContent('Cancelado')
  })

  it('nada entendido', async () => {
    setup({ propose: { items: [], not_understood: [], message: 'No he entendido nada que apuntar' } })
    await openPage()
    await proposeText('hola')
    expect(await screen.findByRole('heading', { name: 'No he entendido nada que apuntar.' })).toBeInTheDocument()
    expect(textbox()).toHaveValue('hola')
  })

  it.each([
    ['ocupado', apiError(503, 'El asistente está ocupado, prueba en unos segundos'), 'El asistente está ocupado, prueba en unos segundos.', true],
    ['no disponible', apiError(503, 'El asistente no está disponible ahora mismo'), 'El asistente no está disponible ahora mismo.', false],
    ['tiempo agotado', apiError(504, 'El asistente ha tardado demasiado'), 'El asistente ha tardado demasiado.', true],
    ['límite', apiError(429, 'Has usado mucho el asistente; prueba dentro de unos minutos.'), 'Has usado mucho el asistente', false],
    ['sin conexión', apiError(0, 'Failed to fetch'), 'Sin conexión', true],
  ])('%s: mensaje claro y el texto sigue', async (_, err, text, retry) => {
    setup({ propose: err })
    await openPage()
    await proposeText()
    const alert = await screen.findByRole('alert')
    expect(alert).toHaveTextContent(text)
    expect(textbox()).toHaveValue(TEXT)
    expect(within(alert).queryByRole('button', { name: 'Reintentar' }) !== null).toBe(retry)
  })

  it('sin conexión antes de enviar: no llama al servidor', async () => {
    const send = setup()
    await openPage()
    Object.defineProperty(navigator, 'onLine', { configurable: true, value: false })
    await proposeText()
    expect(await screen.findByRole('alert')).toHaveTextContent('Sin conexión')
    expect(calls(send, '/propose')).toHaveLength(0)
  })

  it('motor apagado según /status: no disponible, con enlaces para apuntar a mano', async () => {
    setup({ status: { ...STATUS, available: false } })
    await openPage()
    expect(await screen.findByText(/no está disponible ahora mismo/)).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Proponer' })).toBeDisabled()
    expect(screen.getByRole('link', { name: 'Ver la compra' })).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Volver a comprobar' })).toBeInTheDocument()
  })

  it('sin módulos destino activos: explica qué activar', async () => {
    setup({ status: { ...STATUS, modules: [] } })
    await openPage()
    expect(await screen.findByText(/Activa la lista de la compra, el calendario o las tareas/)).toBeInTheDocument()
  })

  it('un error inesperado va al ErrorBoundary', async () => {
    setup({ propose: apiError(500, 'boom') })
    await openPage()
    await proposeText()
    expect(await screen.findByRole('heading', { name: 'Algo ha fallado' })).toBeInTheDocument()
  })
})

describe('widget del panel', () => {
  it('«Apunta algo…» lleva al asistente con el texto, sin ponerlo en la URL ni en almacenamiento', async () => {
    const send = setup({ onlyAssistant: true })
    const router = renderApp('/h/h1')
    const box = await screen.findByRole('textbox', { name: 'Apunta algo…' })
    fireEvent.change(box, { target: { value: 'compra pan' } })
    fireEvent.click(screen.getByRole('button', { name: 'Apuntar' }))
    expect(await screen.findByRole('heading', { level: 1, name: 'Asistente' })).toBeInTheDocument()
    expect(textbox()).toHaveValue('compra pan')
    expect(router.state.location.href).toBe('/h/h1/assistant')
    expect(JSON.stringify(router.state.location.state ?? {})).not.toContain('compra pan')
    expect(JSON.stringify({ ...localStorage })).not.toContain('compra pan')
    expect(JSON.stringify({ ...sessionStorage })).not.toContain('compra pan')
    expect(calls(send, '/propose')).toHaveLength(0)
  })
})
