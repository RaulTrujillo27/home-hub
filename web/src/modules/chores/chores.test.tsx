import { cleanup, fireEvent, screen, waitFor, within } from '@testing-library/react'
import { pb } from '../../lib/pb'
import { queryClient } from '../../lib/queryClient'
import { apiError, hubCalls, listResult, mockActivity, mockHubSend, moduleItem, renderApp, signIn } from '../../test/utils'
import { modules } from '../index'
import { agendaKey, tasksKey } from './api'

const casa = (id: string, name: string, extra: Record<string, unknown> = {}) => ({
  id, collectionId: 'c', collectionName: 'households', name, icon: '🏡', timezone: 'Europe/Madrid', currency: 'EUR', ...extra,
})
const ana = { id: 'u1', email: 'ana@example.com', name: 'Ana' }
const luis = { id: 'u2', name: 'Luis' }

type Item = Record<string, unknown>
const item = (task: string, title: string, day: string, extra: Item = {}): Item => ({
  task, title, icon: '🧹', day, due_on: `${day} 11:00:00.000Z`, assign_mode: 'rotation', assignee: 'u1', pending: true, overdue: false, ...extra,
})
const agenda = (items: Item[], extra: Item = {}) => ({
  from: '2026-11-30', to: '2026-12-06', today: '2026-11-30', timezone: 'Europe/Madrid', items, undated: [], ...extra,
})
const undated = (task: string, title: string, assignees: string[], extra: Item = {}): Item => ({
  task, title, icon: '🖌️', assign_mode: assignees.length ? 'fixed' : 'anyone', assignee: assignees[0] ?? '', assignees, ...extra,
})
const AGENDA = agenda([
  item('t2', 'Regar las plantas', '2026-11-26', { overdue: true, assignee: '', assign_mode: 'anyone', icon: '🪴' }),
  item('t1', 'Sacar la basura', '2026-11-30', { icon: '🗑️' }),
  item('t1', 'Sacar la basura', '2026-12-01', { icon: '🗑️', pending: false, assignee: 'u2' }),
  item('t3', 'Limpiar el baño', '2026-12-02', { icon: '🛁', assignee: 'u2', assign_mode: 'fixed' }),
])

function task(id: string, title: string, extra: Item = {}) {
  return {
    id, collectionName: 'chores_tasks', household: 'h1', title, icon: '🧹', repeat: 'every_days', interval_days: 1, weekdays: [],
    month_day: 0, due_on: '2026-11-30 11:00:00.000Z', assign_mode: 'rotation', assignee: '', rotation: ['u1', 'u2'], turn: 'u1',
    paused: false, created_by: 'u1', updated_by: 'u1', created: '2026-11-01 10:00:00.000Z', updated: '2026-11-01 10:00:00.000Z', ...extra,
  }
}
const TASKS = [
  task('t1', 'Sacar la basura', { icon: '🗑️' }),
  task('t2', 'Regar las plantas', { icon: '🪴', assign_mode: 'anyone', rotation: [], turn: '', repeat: 'weekdays', interval_days: 0, weekdays: ['mon', 'thu'] }),
  task('t3', 'Limpiar el baño', { icon: '🛁', assign_mode: 'fixed', assignee: 'u2', rotation: [], turn: '', repeat: 'monthly', interval_days: 0, month_day: 31 }),
  task('t4', 'Limpiar el horno', { icon: '♨️', paused: true }),
]

function completion(id: string, extra: Item = {}) {
  return {
    id, collectionName: 'chores_completions', household: 'h1', task: 't1', task_title: 'Sacar la basura', kind: 'done', done_by: 'u1',
    due_to: 'u1', due_on: '2026-11-28 11:00:00.000Z', done_at: '2026-11-28 19:00:00.000Z', prev_due_on: '', prev_turn: '', ...extra,
  }
}

type Fn = (path: string, body: Record<string, string>) => unknown
type Setup = {
  agenda?: unknown | Error | ((path: string) => unknown)
  tasks?: unknown[] | Error
  history?: unknown[] | Error | ((filter: string) => unknown[])
  action?: Fn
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
  const send = mockHubSend(s.modules ?? { h1: [moduleItem('chores', true)] }, (path: string, options: { body?: Record<string, string> }) => {
    if (path.includes('/agenda')) {
      const a = s.agenda ?? AGENDA
      if (a instanceof Error) throw a
      return typeof a === 'function' ? a(path) : structuredClone(a)
    }
    const m = /\/tasks\/([^/]+)\/(done|skip|postpone|undo)$/.exec(path)
    if (m && s.action) return s.action(path, options.body ?? {})
    if (m?.[2] === 'undo') return { task: task(m[1]!, 'x') }
    if (m?.[2] === 'postpone') return { task: task(m[1]!, 'x') }
    if (m) return { task: task(m[1]!, 'x'), completion: completion('c-new', { task: m[1] }) }
    return {}
  })
  const tasks = vi.spyOn(pb.collection('chores_tasks'), 'getFullList').mockImplementation((async () => {
    const t = s.tasks ?? TASKS
    if (t instanceof Error) throw t
    return structuredClone(t)
  }) as never)
  const history = vi.spyOn(pb.collection('chores_completions'), 'getFullList').mockImplementation((async (opts?: { filter?: string }) => {
    const h = s.history ?? []
    if (h instanceof Error) throw h
    return structuredClone(typeof h === 'function' ? h(opts?.filter ?? '') : h)
  }) as never)
  return { send, tasks, history }
}

const actionCalls = (send: Parameters<typeof hubCalls>[0]) =>
  hubCalls(send).filter(([path]) => /\/tasks\//.test(String(path))) as [string, { method?: string; body?: unknown }][]
const sheet = () => screen.getByRole('dialog')
const tab = (name: string) => fireEvent.click(screen.getByRole('button', { name }))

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

describe('registro', () => {
  it('Tareas está registrado con su manifiesto completo y sin dependencias', () => {
    const m = modules.find((x) => x.id === 'chores')
    expect(m).toMatchObject({ name: 'Tareas', dependencies: [] })
    expect(m?.Widget).toBeDefined()
    expect(m?.description).toBeTruthy()
  })

  it('las claves de caché van bajo la casa', () => {
    expect(agendaKey('h1').slice(0, 3)).toEqual(['household', 'h1', 'chores'])
    expect(tasksKey('h2').slice(0, 3)).toEqual(['household', 'h2', 'chores'])
  })
})

describe('Hoy', () => {
  it('atrasadas arriba, luego las de hoy; a quién le toca con nombre y color; «Hecho» de 44 px', async () => {
    setup()
    renderApp('/h/h1/chores')
    expect(await screen.findByRole('heading', { level: 1, name: 'Tareas' })).toBeInTheDocument()
    const list = await screen.findByRole('list', { name: 'Tareas de hoy' })
    const rows = within(list).getAllByRole('listitem')
    expect(rows).toHaveLength(2)
    expect(rows[0]).toHaveTextContent('Regar las plantas')
    expect(rows[0]).toHaveTextContent('Atrasada · desde el jueves')
    expect(rows[0]).toHaveTextContent('Cualquiera')
    expect(rows[1]).toHaveTextContent('Sacar la basura')
    expect(rows[1]).toHaveTextContent('Te toca a ti')
    const done = within(rows[1]!).getByRole('button', { name: 'Hecho: Sacar la basura' })
    expect(done.className).toContain('min-h-11')
    expect(within(rows[1]!).getByRole('button', { name: 'Más opciones: Sacar la basura' }).className).toContain('min-w-11')
    expect(screen.queryByText('Limpiar el baño')).not.toBeInTheDocument()
  })

  it('carga: esqueleto mientras llega la agenda', async () => {
    const { send } = setup()
    const original = send.getMockImplementation()!
    send.mockImplementation(((path: string, o: unknown) => (String(path).includes('/agenda') ? new Promise(() => {}) : original(path, o as never))) as never)
    renderApp('/h/h1/chores')
    expect(await screen.findByText('Cargando tareas…')).toBeInTheDocument()
  })

  it('vacío sin tareas: invita a crear la primera', async () => {
    setup({ agenda: agenda([]), tasks: [] })
    renderApp('/h/h1/chores')
    expect(await screen.findByRole('heading', { name: 'Aún no hay tareas' })).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'Crear la primera' }))
    expect(screen.getByRole('dialog', { name: 'Nueva tarea' })).toBeInTheDocument()
  })

  it('vacío con tareas: no hay tareas para hoy', async () => {
    setup({ agenda: agenda([item('t3', 'Limpiar el baño', '2026-12-02')]) })
    renderApp('/h/h1/chores')
    expect(await screen.findByRole('heading', { name: 'No hay tareas para hoy' })).toBeInTheDocument()
  })

  it('sin conexión: error claro con «Reintentar» que recupera', async () => {
    let offline = true
    setup({ agenda: () => {
      if (offline) throw apiError(0, 'Failed to fetch')
      return structuredClone(AGENDA)
    } })
    renderApp('/h/h1/chores')
    expect(await screen.findByText(/No se puede conectar/)).toBeInTheDocument()
    offline = false
    fireEvent.click(screen.getByRole('button', { name: 'Reintentar' }))
    expect(await screen.findByText('Sacar la basura')).toBeInTheDocument()
  })

  it('un 403 se muestra como error esperado', async () => {
    setup({ agenda: apiError(403, 'No eres miembro de esta casa.') })
    renderApp('/h/h1/chores')
    expect(await screen.findByText(/Ya no tienes acceso a las tareas de esta casa/)).toBeInTheDocument()
  })

  it('al cambiar de casa no se mezclan datos', async () => {
    setup({
      modules: { h1: [moduleItem('chores', true)], h2: [moduleItem('chores', true)] },
      households: { h1: casa('h1', 'Casa Pérez'), h2: casa('h2', 'Casa Playa') },
      agenda: (path: string) => agenda([item('x', path.includes('/h2/') ? 'Tarea de la playa' : 'Tarea de Pérez', '2026-11-30')]),
    })
    const router = renderApp('/h/h1/chores')
    await screen.findByText('Tarea de Pérez')
    await router.navigate({ to: '/h/$householdId/$moduleId', params: { householdId: 'h2', moduleId: 'chores' } })
    expect(await screen.findByText('Tarea de la playa')).toBeInTheDocument()
    expect(screen.queryByText('Tarea de Pérez')).not.toBeInTheDocument()
  })
})

describe('acciones', () => {
  it('«Hecho» envía la vez, lo anuncia con «Deshacer» y deshacer envía la marca; la agenda se refresca', async () => {
    const { send } = setup()
    renderApp('/h/h1/chores')
    fireEvent.click(await screen.findByRole('button', { name: 'Hecho: Sacar la basura' }))
    expect(await screen.findByText('«Sacar la basura» hecha.')).toBeInTheDocument()
    expect(screen.getByText('«Sacar la basura» hecha.').closest('[aria-live]')).toHaveAttribute('aria-live', 'polite')
    const [path, opts] = actionCalls(send)[0]!
    expect(path).toBe('/api/m/chores/households/h1/tasks/t1/done')
    expect(opts).toMatchObject({ method: 'POST', body: { due_on: '2026-11-30' } })
    const agendaCalls = () => hubCalls(send).filter(([p]) => String(p).includes('/agenda')).length
    await waitFor(() => expect(agendaCalls()).toBe(2))
    const before = agendaCalls()

    fireEvent.click(screen.getByRole('button', { name: 'Deshacer' }))
    expect(await screen.findByText('Deshecho: «Sacar la basura» vuelve a estar pendiente.')).toBeInTheDocument()
    const [undoPath, undoOpts] = actionCalls(send)[1]!
    expect(undoPath).toBe('/api/m/chores/households/h1/tasks/t1/undo')
    expect(undoOpts).toMatchObject({ method: 'POST', body: { completion: 'c-new' } })
    await waitFor(() => expect(agendaCalls()).toBeGreaterThan(before))
  })

  it('doble marca: el 409 se explica en línea y se refresca la lista', async () => {
    let calls = 0
    const { send } = setup({
      agenda: () => (calls++ === 0 ? structuredClone(AGENDA) : agenda([])),
      action: () => {
        throw apiError(409, 'Esta tarea ya estaba hecha o ha cambiado. Actualiza la lista.')
      },
    })
    renderApp('/h/h1/chores')
    fireEvent.click(await screen.findByRole('button', { name: 'Hecho: Sacar la basura' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('Esta tarea ya estaba hecha o ha cambiado. La lista se ha actualizado.')
    await waitFor(() => expect(screen.queryByText('Sacar la basura')).not.toBeInTheDocument())
    expect(hubCalls(send).filter(([p]) => String(p).includes('/agenda')).length).toBeGreaterThan(1)
  })

  it('menú: «Saltar esta vez» y «Posponer a mañana» envían su acción y se anuncian', async () => {
    const { send } = setup()
    renderApp('/h/h1/chores')
    fireEvent.click(await screen.findByRole('button', { name: 'Más opciones: Sacar la basura' }))
    fireEvent.click(within(sheet()).getByRole('button', { name: 'Saltar esta vez' }))
    expect(await screen.findByText('«Sacar la basura» saltada esta vez.')).toBeInTheDocument()
    expect(actionCalls(send)[0]![0]).toBe('/api/m/chores/households/h1/tasks/t1/skip')
    expect(actionCalls(send)[0]![1]).toMatchObject({ body: { due_on: '2026-11-30' } })

    fireEvent.click(screen.getByRole('button', { name: 'Más opciones: Sacar la basura' }))
    fireEvent.click(within(sheet()).getByRole('button', { name: 'Posponer a mañana' }))
    expect(await screen.findByText('«Sacar la basura» pospuesta a mañana.')).toBeInTheDocument()
    expect(actionCalls(send)[1]![0]).toBe('/api/m/chores/households/h1/tasks/t1/postpone')
    expect(actionCalls(send)[1]![1]).toMatchObject({ body: { due_on: '2026-11-30', to: '2026-12-01' } })
  })

  it('menú: «Editar tarea» abre el formulario de esa tarea', async () => {
    setup()
    renderApp('/h/h1/chores')
    fireEvent.click(await screen.findByRole('button', { name: 'Más opciones: Sacar la basura' }))
    fireEvent.click(within(sheet()).getByRole('button', { name: 'Editar tarea' }))
    const dialog = await screen.findByRole('dialog', { name: 'Editar tarea' })
    expect(within(dialog).getByLabelText(/Nombre|Título|Tarea/)).toHaveValue('Sacar la basura')
  })

  it('cambiar de vista limpia el aviso «Deshacer»', async () => {
    setup()
    renderApp('/h/h1/chores')
    fireEvent.click(await screen.findByRole('button', { name: 'Hecho: Sacar la basura' }))
    expect(await screen.findByRole('button', { name: 'Deshacer' })).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'Todas las tareas' }))
    expect(screen.queryByRole('button', { name: 'Deshacer' })).not.toBeInTheDocument()
  })

  it('posponer a otro día: el error del servidor se ve en la hoja', async () => {
    const { send } = setup({
      action: () => {
        throw apiError(400, 'Elige un día entre hoy y la siguiente vez, después de la fecha prevista.')
      },
    })
    renderApp('/h/h1/chores')
    fireEvent.click(await screen.findByRole('button', { name: 'Más opciones: Regar las plantas' }))
    const dialog = sheet()
    expect(within(dialog).getByRole('button', { name: 'Posponer a mañana' })).toBeInTheDocument()
    fireEvent.change(within(dialog).getByLabelText('Otro día'), { target: { value: '2026-12-20' } })
    fireEvent.click(within(dialog).getByRole('button', { name: 'Posponer a ese día' }))
    expect(await within(sheet()).findByRole('alert')).toHaveTextContent('Elige un día entre hoy')
    expect(actionCalls(send)[0]![1]).toMatchObject({ body: { due_on: '2026-11-26', to: '2026-12-20' } })
  })
})

describe('Semana y Por persona', () => {
  it('Semana: los 7 días con las repeticiones y turnos previstos; solo la vez pendiente se puede marcar', async () => {
    setup()
    renderApp('/h/h1/chores')
    await screen.findByText('Sacar la basura')
    tab('Semana')
    const today = screen.getByRole('region', { name: 'Hoy' })
    expect(within(today).getByText('Regar las plantas')).toBeInTheDocument()
    expect(within(today).getByText('Sacar la basura')).toBeInTheDocument()
    const tomorrow = screen.getByRole('region', { name: 'Mañana' })
    expect(within(tomorrow).getByText('Sacar la basura')).toBeInTheDocument()
    expect(within(tomorrow).getByText('Le toca a Luis')).toBeInTheDocument()
    expect(within(tomorrow).queryByRole('button', { name: /Hecho/ })).not.toBeInTheDocument()
    const wed = screen.getByRole('region', { name: 'miércoles, 2 de diciembre' })
    expect(within(wed).getByRole('button', { name: 'Hecho: Limpiar el baño' })).toBeInTheDocument()
    expect(within(screen.getByRole('region', { name: 'domingo, 6 de diciembre' })).getByText('Nada previsto')).toBeInTheDocument()
  })

  it('Por persona: cada uno con su nombre (no solo color) y «Para cualquiera» aparte', async () => {
    setup()
    renderApp('/h/h1/chores')
    await screen.findByText('Sacar la basura')
    tab('Por persona')
    const anita = screen.getByRole('region', { name: /Anita/ })
    expect(within(anita).getByText('Sacar la basura')).toBeInTheDocument()
    const luisBox = screen.getByRole('region', { name: /Luis/ })
    expect(within(luisBox).getAllByRole('listitem')).toHaveLength(2)
    const anyone = screen.getByRole('region', { name: /Para cualquiera/ })
    expect(within(anyone).getByText('Regar las plantas')).toBeInTheDocument()
  })
})

describe('alta y edición', () => {
  it('crea una tarea por turnos: resumen de la repetición, primera fecha de hoy en la zona de la casa y orden de turnos', async () => {
    // 12:00 UTC on 30 Nov is already 1 Dec in Auckland.
    vi.setSystemTime(new Date('2026-11-30T12:00:00Z'))
    setup({ households: { h1: casa('h1', 'Casa Kiwi', { timezone: 'Pacific/Auckland' }) } })
    const invalidate = vi.spyOn(queryClient, 'invalidateQueries')
    const create = vi.spyOn(pb.collection('chores_tasks'), 'create').mockResolvedValue(task('t9', 'Fregar') as never)
    renderApp('/h/h1/chores')
    await screen.findByText('Sacar la basura')
    fireEvent.click(screen.getByRole('button', { name: 'Nueva tarea' }))
    const dialog = screen.getByRole('dialog', { name: 'Nueva tarea' })
    expect(within(dialog).getByLabelText('Título')).toHaveFocus()
    expect(within(dialog).getByLabelText('Primera vez')).toHaveValue('2026-12-01')

    fireEvent.change(within(dialog).getByLabelText('Título'), { target: { value: '  Fregar  ' } })
    fireEvent.change(within(dialog).getByLabelText('Se repite'), { target: { value: 'weekdays' } })
    fireEvent.click(within(dialog).getByRole('button', { name: 'Guardar' }))
    expect(within(dialog).getByText('Elige al menos un día de la semana.')).toBeInTheDocument()
    expect(create).not.toHaveBeenCalled()

    fireEvent.click(within(dialog).getByRole('checkbox', { name: 'viernes' }))
    fireEvent.click(within(dialog).getByRole('checkbox', { name: 'martes' }))
    expect(within(dialog).getByText('Cada martes y viernes')).toBeInTheDocument()

    fireEvent.click(within(dialog).getByRole('radio', { name: 'Por turnos' }))
    const turns = await within(dialog).findByRole('list', { name: 'Orden de los turnos' })
    await waitFor(() => expect(within(turns).getAllByRole('listitem')).toHaveLength(2))
    fireEvent.click(within(turns).getByRole('button', { name: 'Bajar a Anita' }))
    expect(within(turns).getAllByRole('listitem')[0]).toHaveTextContent('Luis')
    expect(within(dialog).getByRole('status')).toHaveTextContent('Anita pasa al puesto 2.')

    fireEvent.click(within(dialog).getByRole('button', { name: 'Guardar' }))
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument())
    expect(create).toHaveBeenCalledWith({
      household: 'h1', title: 'Fregar', icon: '', repeat: 'weekdays', interval_days: 0, weekdays: ['tue', 'fri'], month_day: 0,
      due_on: '2026-12-01', assign_mode: 'rotation', assignees: [], rotation: ['u2', 'u1'],
    })
    expect(await screen.findByText('Tarea creada.')).toBeInTheDocument()
    // Creating a task records an activity event (D10): the feed is refreshed.
    expect(invalidate).toHaveBeenCalledWith({ queryKey: ['household', 'h1', 'activity'] })
  })

  it('mensual el 31 avisa del último día; persona fija; el error del servidor se ve en línea', async () => {
    setup()
    vi.spyOn(pb.collection('chores_tasks'), 'create').mockRejectedValue(apiError(400, 'Esta casa ya tiene el máximo de 200 tareas.'))
    renderApp('/h/h1/chores')
    await screen.findByText('Sacar la basura')
    fireEvent.click(screen.getByRole('button', { name: 'Nueva tarea' }))
    const dialog = sheet()
    fireEvent.change(within(dialog).getByLabelText('Título'), { target: { value: 'Pagar comunidad' } })
    fireEvent.change(within(dialog).getByLabelText('Se repite'), { target: { value: 'monthly' } })
    fireEvent.change(within(dialog).getByLabelText('Día del mes'), { target: { value: '31' } })
    expect(within(dialog).getByText('El día 31 de cada mes (o el último)')).toBeInTheDocument()
    // «Personas concretas» (#150) replaces «Una persona»: you are chosen by default.
    fireEvent.click(within(dialog).getByRole('radio', { name: 'Personas concretas' }))
    await waitFor(() => expect(within(dialog).getByRole('checkbox', { name: 'Anita' })).toBeChecked())
    fireEvent.click(within(dialog).getByRole('button', { name: 'Guardar' }))
    expect(await within(dialog).findByText('Esta casa ya tiene el máximo de 200 tareas.')).toBeInTheDocument()
  })

  it('edita: carga sus datos, avisa de quien ya no está en la casa y no envía la fecha ni la casa', async () => {
    setup({ tasks: [task('t1', 'Sacar la basura', { rotation: ['u1', 'gone', 'u2'] })] })
    const update = vi.spyOn(pb.collection('chores_tasks'), 'update').mockResolvedValue(task('t1', 'Sacar') as never)
    renderApp('/h/h1/chores')
    await screen.findByText('Sacar la basura')
    tab('Todas las tareas')
    fireEvent.click(await screen.findByRole('button', { name: 'Editar Sacar la basura' }))
    const dialog = screen.getByRole('dialog', { name: 'Editar tarea' })
    expect(within(dialog).getByLabelText('Título')).toHaveValue('Sacar la basura')
    expect(within(dialog).queryByLabelText('Primera vez')).not.toBeInTheDocument()
    expect(within(dialog).getByText('Antiguo miembro ya no está en la casa: se quitará de los turnos.')).toBeInTheDocument()
    expect(within(dialog).getByText('Cada día')).toBeInTheDocument()
    fireEvent.click(within(dialog).getByRole('button', { name: 'Guardar cambios' }))
    await waitFor(() => expect(update).toHaveBeenCalled())
    expect(update).toHaveBeenCalledWith('t1', {
      title: 'Sacar la basura', icon: '🧹', repeat: 'every_days', interval_days: 1, weekdays: [], month_day: 0,
      assign_mode: 'rotation', assignees: [], rotation: ['u1', 'u2'],
    })
  })
})

describe('Todas las tareas', () => {
  it('lista con pausadas; pausar y reanudar; estados de error', async () => {
    setup()
    const update = vi.spyOn(pb.collection('chores_tasks'), 'update').mockResolvedValue(task('t1', 'x') as never)
    renderApp('/h/h1/chores')
    await screen.findByText('Sacar la basura')
    tab('Todas las tareas')
    const list = await screen.findByRole('list', { name: 'Todas las tareas' })
    expect(within(list).getAllByRole('listitem')).toHaveLength(4)
    expect(within(list).getByText('Limpiar el horno').closest('li')).toHaveTextContent('En pausa')
    expect(within(list).getByText('Limpiar el baño').closest('li')).toHaveTextContent('El día 31 de cada mes (o el último) · Luis')
    expect(within(list).getByText('Regar las plantas').closest('li')).toHaveTextContent('Cada lunes y jueves · Cualquiera')
    fireEvent.click(within(list).getByRole('button', { name: 'Pausar Sacar la basura' }))
    await waitFor(() => expect(update).toHaveBeenCalledWith('t1', { paused: true }))
    expect(await screen.findByText('«Sacar la basura» en pausa.')).toBeInTheDocument()
    fireEvent.click(within(list).getByRole('button', { name: 'Reanudar Limpiar el horno' }))
    await waitFor(() => expect(update).toHaveBeenCalledWith('t4', { paused: false }))
  })

  it('error al cargar con Reintentar', async () => {
    setup({ tasks: apiError(0, 'Failed to fetch') })
    renderApp('/h/h1/chores')
    await screen.findByText('Sacar la basura')
    tab('Todas las tareas')
    expect(await screen.findByText(/No se puede conectar/)).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Reintentar' })).toBeInTheDocument()
  })

  it('borrar pide confirmación con cuántas veces anotadas se borran', async () => {
    setup()
    const count = vi.spyOn(pb.collection('chores_completions'), 'getList').mockResolvedValue(listResult([], 1, 1) as never)
    count.mockResolvedValue({ ...listResult([]), totalItems: 37 } as never)
    const remove = vi.spyOn(pb.collection('chores_tasks'), 'delete').mockResolvedValue(true as never)
    renderApp('/h/h1/chores')
    await screen.findByText('Sacar la basura')
    tab('Todas las tareas')
    fireEvent.click(await screen.findByRole('button', { name: 'Editar Sacar la basura' }))
    fireEvent.click(within(sheet()).getByRole('button', { name: 'Borrar tarea' }))
    expect(await within(sheet()).findByText('Se borrarán también las 37 veces anotadas.')).toBeInTheDocument()
    expect(count).toHaveBeenCalledWith(1, 1, expect.objectContaining({ filter: 'household = "h1" && task = "t1"' }))
    fireEvent.click(within(sheet()).getByRole('button', { name: 'Sí, borrar' }))
    await waitFor(() => expect(remove).toHaveBeenCalledWith('t1'))
    expect(await screen.findByText('Tarea borrada.')).toBeInTheDocument()
  })
})

describe('Historial', () => {
  const HISTORY = [
    completion('c3', { done_at: '2026-11-29 20:00:00.000Z', due_on: '2026-11-29 11:00:00.000Z', done_by: 'u2', due_to: 'u1' }),
    completion('c1', { done_at: '2026-11-28 19:00:00.000Z' }),
    completion('c2', { task: 't2', task_title: 'Regar las plantas', kind: 'skipped', done_by: 'gone', due_to: '', done_at: '2026-11-20 08:00:00.000Z' }),
  ]

  it('por mes en la zona de la casa: quién la hizo, a quién le tocaba y «Deshacer» solo en la última de cada tarea', async () => {
    const { history, send } = setup({ history: HISTORY })
    renderApp('/h/h1/chores')
    await screen.findByText('Sacar la basura')
    tab('Historial')
    expect(await screen.findByRole('heading', { name: 'noviembre de 2026' })).toBeInTheDocument()
    expect(history).toHaveBeenCalledWith(expect.objectContaining({
      filter: 'household = "h1" && done_at >= "2026-10-31 23:00:00.000Z" && done_at < "2026-11-30 23:00:00.000Z"',
      sort: '-done_at,-id',
    }))
    const list = await screen.findByRole('list', { name: 'Historial de noviembre de 2026' })
    const rows = within(list).getAllByRole('listitem')
    expect(rows).toHaveLength(3)
    expect(rows[0]).toHaveTextContent('Hecha por Luis · le tocaba a Anita')
    expect(rows[2]).toHaveTextContent('Saltada por Antiguo miembro · para cualquiera')
    expect(within(rows[0]!).getByRole('button', { name: 'Deshacer: Sacar la basura' })).toBeInTheDocument()
    expect(within(rows[1]!).queryByRole('button', { name: /Deshacer/ })).not.toBeInTheDocument()
    expect(within(rows[2]!).getByRole('button', { name: 'Deshacer: Regar las plantas' })).toBeInTheDocument()

    fireEvent.change(screen.getByLabelText('Persona'), { target: { value: 'u1' } })
    expect(within(screen.getByRole('list', { name: /Historial/ })).getAllByRole('listitem')).toHaveLength(1)
    fireEvent.change(screen.getByLabelText('Persona'), { target: { value: '' } })
    fireEvent.change(screen.getByLabelText('Tarea'), { target: { value: 't2' } })
    expect(within(screen.getByRole('list', { name: /Historial/ })).getAllByRole('listitem')).toHaveLength(1)
    fireEvent.change(screen.getByLabelText('Tarea'), { target: { value: '' } })

    fireEvent.click(within(screen.getAllByRole('listitem')[0]!).getByRole('button', { name: 'Deshacer: Sacar la basura' }))
    await waitFor(() => expect(actionCalls(send)[0]![0]).toBe('/api/m/chores/households/h1/tasks/t1/undo'))
    expect(actionCalls(send)[0]![1]).toMatchObject({ body: { completion: 'c3' } })
  })

  it('meses en la zona de la casa (distinta de la del navegador) y vacío', async () => {
    vi.setSystemTime(new Date('2026-11-30T12:00:00Z'))
    const { history } = setup({ history: [], households: { h1: casa('h1', 'Casa Kiwi', { timezone: 'Pacific/Auckland' }) } })
    renderApp('/h/h1/chores')
    await screen.findByText('Sacar la basura')
    tab('Historial')
    expect(await screen.findByRole('heading', { name: 'diciembre de 2026' })).toBeInTheDocument()
    expect(await screen.findByRole('heading', { name: 'Nada anotado en diciembre' })).toBeInTheDocument()
    expect(history).toHaveBeenCalledWith(expect.objectContaining({ filter: expect.stringContaining('done_at >= "2026-11-30 11:00:00.000Z"') }))
    fireEvent.click(screen.getByRole('button', { name: 'Mes anterior' }))
    expect(await screen.findByRole('heading', { name: 'noviembre de 2026' })).toBeInTheDocument()
  })

  it('en un mes pasado, «Deshacer» no sale si la tarea tiene marcas posteriores', async () => {
    const { history } = setup({
      history: (filter: string) => (filter.includes('<') ? [completion('c1', { done_at: '2026-10-28 19:00:00.000Z' })] : [{ id: 'c5', task: 't1' }]),
    })
    renderApp('/h/h1/chores')
    await screen.findByText('Sacar la basura')
    tab('Historial')
    await screen.findByRole('heading', { name: 'noviembre de 2026' })
    fireEvent.click(screen.getByRole('button', { name: 'Mes anterior' }))
    const list = await screen.findByRole('list', { name: 'Historial de octubre de 2026' })
    expect(within(list).getByText('Sacar la basura')).toBeInTheDocument()
    await waitFor(() => expect(history).toHaveBeenCalledWith(expect.objectContaining({ fields: 'id,task' })))
    expect(within(list).queryByRole('button', { name: /Deshacer/ })).not.toBeInTheDocument()
  })

  it('error al cargar el historial con Reintentar', async () => {
    setup({ history: apiError(0, 'Failed to fetch') })
    renderApp('/h/h1/chores')
    await screen.findByText('Sacar la basura')
    tab('Historial')
    expect(await screen.findByText(/No se puede conectar/)).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Reintentar' })).toBeInTheDocument()
  })
})

describe('widget del panel', () => {
  const WIDGET_AGENDA = agenda([
    item('t2', 'Regar las plantas', '2026-11-26', { overdue: true, assignee: 'u2', assign_mode: 'fixed' }),
    item('t5', 'Poner la lavadora', '2026-11-30', { assignee: 'u2' }),
    item('t6', 'Tender', '2026-11-30', { assignee: '' }),
    item('t1', 'Sacar la basura', '2026-11-30', { assignee: 'u1' }),
    item('t3', 'Limpiar el baño', '2026-12-02', { assignee: 'u1' }),
  ])

  it('cuántas quedan (y atrasadas) y hasta 3, primero las tuyas, con «Hecho» directo', async () => {
    const { send } = setup({ agenda: WIDGET_AGENDA })
    renderApp('/h/h1')
    expect(await screen.findByText('Quedan 4 para hoy (1 atrasada).')).toBeInTheDocument()
    const list = screen.getByRole('list', { name: 'Tareas de hoy' })
    const rows = within(list).getAllByRole('listitem')
    expect(rows).toHaveLength(3)
    expect(rows[0]).toHaveTextContent('Sacar la basura')
    expect(rows[0]).toHaveTextContent('Te toca a ti')
    expect(rows[1]).toHaveTextContent('Le toca a Luis')
    fireEvent.click(within(rows[0]!).getByRole('button', { name: 'Hecho: Sacar la basura' }))
    expect(await screen.findByText('«Sacar la basura» hecha.')).toBeInTheDocument()
    expect(actionCalls(send)[0]![0]).toBe('/api/m/chores/households/h1/tasks/t1/done')
    expect(screen.getByRole('link', { name: 'Ver tareas' })).toBeInTheDocument()
  })

  it('vacío: nada pendiente hoy', async () => {
    setup({ agenda: agenda([]) })
    renderApp('/h/h1')
    expect(await screen.findByText('Nada pendiente hoy.')).toBeInTheDocument()
  })

  it('error con reintentar', async () => {
    setup({ agenda: apiError(0, 'Failed to fetch') })
    renderApp('/h/h1')
    expect(await screen.findByText(/No se puede conectar/)).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Reintentar' })).toBeInTheDocument()
  })

  it('un error inesperado (500) va al ErrorBoundary del widget', async () => {
    setup({ agenda: apiError(500, 'boom') })
    vi.spyOn(console, 'error').mockImplementation(() => {})
    renderApp('/h/h1')
    expect(await screen.findByText('No se ha podido mostrar «Tareas».', {}, { timeout: 4000 })).toBeInTheDocument()
  })
})

describe('sin fecha y varias personas (#150)', () => {
  const MIXED = agenda([
    item('t1', 'Sacar la basura', '2026-11-30', { assign_mode: 'fixed', assignee: 'u2', assignees: ['u2', 'u1'] }),
    item('t3', 'Limpiar el baño', '2026-12-02', { assignee: 'u2', assignees: ['u2'], assign_mode: 'fixed' }),
  ], {
    undated: [
      undated('t7', 'Pintar los radiadores', ['u1', 'u2']),
      undated('t8', 'Ordenar el trastero', []),
      undated('t9', 'Arreglar la persiana', ['u2']),
    ],
  })
  const UNDATED_TASK = task('t7', 'Pintar los radiadores', {
    icon: '🖌️', repeat: 'once', interval_days: 0, due_on: '', done: false, assign_mode: 'fixed', assignee: 'u1', assignees: ['u1', 'u2'], rotation: [], turn: '',
  })

  it('Hoy: varias personas en la fila y bloque «Sin fecha» debajo con solo «Hecho»; marcarla no envía fecha', async () => {
    const { send } = setup({ agenda: MIXED })
    renderApp('/h/h1/chores')
    const todayRow = within(await screen.findByRole('list', { name: 'Tareas de hoy' })).getByRole('listitem')
    expect(todayRow).toHaveTextContent('Te toca a ti y a Luis')
    const block = screen.getByRole('region', { name: 'Sin fecha' })
    const rows = within(within(block).getByRole('list', { name: 'Tareas sin fecha' })).getAllByRole('listitem')
    expect(rows).toHaveLength(3)
    expect(rows[0]).toHaveTextContent('Pintar los radiadores')
    expect(rows[0]).toHaveTextContent('Te toca a ti y a Luis')
    expect(rows[1]).toHaveTextContent('Cualquiera')
    expect(rows[2]).toHaveTextContent('Le toca a Luis')
    // D4: no skip or postpone for an undated task.
    expect(within(rows[0]!).queryByRole('button', { name: /Más opciones/ })).not.toBeInTheDocument()
    expect(within(rows[0]!).queryByText(/Atrasada/)).not.toBeInTheDocument()

    fireEvent.click(within(rows[0]!).getByRole('button', { name: 'Hecho: Pintar los radiadores' }))
    expect(await screen.findByText('«Pintar los radiadores» hecha.')).toBeInTheDocument()
    const [path, opts] = actionCalls(send)[0]!
    expect(path).toBe('/api/m/chores/households/h1/tasks/t7/done')
    expect(opts).toMatchObject({ method: 'POST', body: {} })
    expect((opts.body as Record<string, unknown>).due_on).toBeUndefined()
  })

  it('Hoy sin nada para hoy pero con tareas sin fecha: lo dice y muestra el bloque', async () => {
    setup({ agenda: agenda([], { undated: [undated('t7', 'Pintar los radiadores', ['u1'])] }) })
    renderApp('/h/h1/chores')
    expect(await screen.findByRole('heading', { name: 'No hay tareas para hoy' })).toBeInTheDocument()
    expect(within(screen.getByRole('region', { name: 'Sin fecha' })).getByText('Pintar los radiadores')).toBeInTheDocument()
  })

  it('Semana: las sin fecha no salen; Por persona: cifra aparte y la de varias personas en cada una', async () => {
    setup({ agenda: MIXED })
    renderApp('/h/h1/chores')
    await screen.findByRole('region', { name: 'Sin fecha' })
    tab('Semana')
    expect(screen.queryByText('Pintar los radiadores')).not.toBeInTheDocument()
    expect(screen.queryByRole('region', { name: 'Sin fecha' })).not.toBeInTheDocument()
    tab('Por persona')
    const anita = screen.getByRole('region', { name: /Anita/ })
    expect(within(anita).getByText('Sacar la basura')).toBeInTheDocument()
    expect(anita).toHaveTextContent('· 1 esta semana')
    expect(anita).toHaveTextContent('· 1 sin fecha')
    const luisBox = screen.getByRole('region', { name: /Luis/ })
    expect(within(luisBox).getAllByRole('listitem')).toHaveLength(2)
    expect(luisBox).toHaveTextContent('· 2 sin fecha')
    const anyone = screen.getByRole('region', { name: /Para cualquiera/ })
    expect(anyone).toHaveTextContent('· 1 sin fecha')
    expect(screen.queryByText('Pintar los radiadores')).not.toBeInTheDocument()
  })

  it('widget: no cuenta las sin fecha como de hoy y las muestra aparte', async () => {
    setup({ agenda: MIXED })
    renderApp('/h/h1')
    expect(await screen.findByText('Queda 1 para hoy.')).toBeInTheDocument()
    expect(within(screen.getByRole('list', { name: 'Tareas de hoy' })).getAllByRole('listitem')).toHaveLength(1)
    expect(screen.getByText('Y 3 sin fecha: Pintar los radiadores, Ordenar el trastero y Arreglar la persiana.')).toBeInTheDocument()
  })

  it('widget: solo sin fecha y más de 3', async () => {
    setup({ agenda: agenda([], { undated: ['A', 'B', 'C', 'D'].map((t, i) => undated(`t${i}`, t, [])) }) })
    renderApp('/h/h1')
    expect(await screen.findByText('Nada pendiente hoy.')).toBeInTheDocument()
    expect(screen.getByText('Y 4 sin fecha: A, B, C y 1 más.')).toBeInTheDocument()
  })

  it('alta «Una vez, sin fecha» para dos personas: sin primera vez ni turnos', async () => {
    setup()
    const create = vi.spyOn(pb.collection('chores_tasks'), 'create').mockResolvedValue(UNDATED_TASK as never)
    renderApp('/h/h1/chores')
    await screen.findByText('Sacar la basura')
    fireEvent.click(screen.getByRole('button', { name: 'Nueva tarea' }))
    const dialog = sheet()
    fireEvent.change(within(dialog).getByLabelText('Título'), { target: { value: 'Pintar los radiadores' } })
    fireEvent.click(within(dialog).getByRole('radio', { name: 'Por turnos' }))
    fireEvent.change(within(dialog).getByLabelText('Se repite'), { target: { value: 'once' } })
    expect(within(dialog).queryByLabelText('Primera vez')).not.toBeInTheDocument()
    expect(within(dialog).queryByRole('radio', { name: 'Por turnos' })).not.toBeInTheDocument()
    expect(within(dialog).getByText('Una vez, sin fecha', { selector: 'p' })).toBeInTheDocument()
    // Turns are not offered for an undated task: it falls back to specific people.
    expect(within(dialog).getByRole('radio', { name: 'Personas concretas' })).toBeChecked()

    const people = within(dialog).getByRole('group', { name: 'Personas' })
    await waitFor(() => expect(within(people).getByRole('checkbox', { name: 'Anita' })).toBeChecked())
    fireEvent.click(within(people).getByRole('checkbox', { name: 'Anita' }))
    fireEvent.click(within(dialog).getByRole('button', { name: 'Guardar' }))
    expect(within(dialog).getByText('Elige a la persona o personas a las que les toca.')).toBeInTheDocument()
    expect(create).not.toHaveBeenCalled()

    fireEvent.click(within(people).getByRole('checkbox', { name: 'Luis' }))
    fireEvent.click(within(people).getByRole('checkbox', { name: 'Anita' }))
    fireEvent.click(within(dialog).getByRole('button', { name: 'Guardar' }))
    await waitFor(() => expect(create).toHaveBeenCalled())
    expect(create).toHaveBeenCalledWith({
      household: 'h1', title: 'Pintar los radiadores', icon: '', repeat: 'once', interval_days: 0, weekdays: [], month_day: 0,
      assign_mode: 'fixed', assignees: ['u2', 'u1'], rotation: [],
    })
    expect(await screen.findByText('Tarea creada.')).toBeInTheDocument()
  })

  it('editar: de repetitiva a sin fecha (D7) y de sin fecha a repetitiva', async () => {
    setup({ tasks: [task('t1', 'Sacar la basura'), UNDATED_TASK] })
    const update = vi.spyOn(pb.collection('chores_tasks'), 'update').mockResolvedValue(UNDATED_TASK as never)
    renderApp('/h/h1/chores')
    await screen.findByText('Sacar la basura')
    tab('Todas las tareas')
    fireEvent.click(await screen.findByRole('button', { name: 'Editar Sacar la basura' }))
    let dialog = screen.getByRole('dialog', { name: 'Editar tarea' })
    fireEvent.change(within(dialog).getByLabelText('Se repite'), { target: { value: 'once' } })
    expect(within(dialog).getByText(/Se quitará la fecha/)).toBeInTheDocument()
    fireEvent.click(within(dialog).getByRole('button', { name: 'Guardar cambios' }))
    await waitFor(() => expect(update).toHaveBeenCalled())
    expect(update).toHaveBeenLastCalledWith('t1', expect.objectContaining({ repeat: 'once', interval_days: 0, assign_mode: 'fixed', assignees: ['u1'], rotation: [] }))
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument())

    fireEvent.click(screen.getByRole('button', { name: 'Editar Pintar los radiadores' }))
    dialog = screen.getByRole('dialog', { name: 'Editar tarea' })
    expect(within(dialog).getByLabelText('Se repite')).toHaveValue('once')
    expect(within(dialog).getByText('Sin fecha: se hace cuando se pueda.')).toBeInTheDocument()
    const people = within(dialog).getByRole('group', { name: 'Personas' })
    expect(within(people).getByRole('checkbox', { name: 'Anita' })).toBeChecked()
    expect(within(people).getByRole('checkbox', { name: 'Luis' })).toBeChecked()
    fireEvent.change(within(dialog).getByLabelText('Se repite'), { target: { value: 'every_days' } })
    expect(within(dialog).getByText(/Empieza hoy/)).toBeInTheDocument()
    fireEvent.click(within(dialog).getByRole('button', { name: 'Guardar cambios' }))
    await waitFor(() => expect(update).toHaveBeenLastCalledWith('t7', expect.objectContaining({ repeat: 'every_days', interval_days: 1, assignees: ['u1', 'u2'] })))
  })

  it('Todas las tareas: solo las no hechas; sin fecha con sus personas', async () => {
    const { tasks } = setup({ tasks: [...TASKS, UNDATED_TASK] })
    renderApp('/h/h1/chores')
    await screen.findByText('Sacar la basura')
    tab('Todas las tareas')
    const list = await screen.findByRole('list', { name: 'Todas las tareas' })
    expect(tasks).toHaveBeenCalledWith(expect.objectContaining({ filter: 'household = "h1" && done = false' }))
    expect(within(list).getByText('Pintar los radiadores').closest('li')).toHaveTextContent('Una vez, sin fecha · Anita y Luis')
  })

  it('Historial: a quiénes les tocaba, sin «vez del» en una sin fecha; deshacer con 409 se explica en línea', async () => {
    const { send } = setup({
      history: [completion('c9', { task: 't7', task_title: 'Pintar los radiadores', done_by: 'u2', due_to: 'u1', due_to_people: ['u1', 'u2'], due_on: '' })],
      action: () => {
        throw apiError(409, 'La tarea ha cambiado desde que se marcó; ya no se puede deshacer.')
      },
    })
    renderApp('/h/h1/chores')
    await screen.findByText('Sacar la basura')
    tab('Historial')
    const list = await screen.findByRole('list', { name: 'Historial de noviembre de 2026' })
    const markRow = within(list).getByRole('listitem')
    expect(markRow).toHaveTextContent('Hecha por Luis · les tocaba a Anita y Luis')
    expect(markRow).not.toHaveTextContent('vez del')
    // Done undated tasks are not in the task list, but the filter still offers them.
    expect(within(screen.getByLabelText('Tarea')).getByRole('option', { name: 'Pintar los radiadores' })).toBeInTheDocument()
    fireEvent.click(within(markRow).getByRole('button', { name: 'Deshacer: Pintar los radiadores' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('La tarea ha cambiado desde que se marcó; ya no se puede deshacer.')
    expect(actionCalls(send)[0]![0]).toBe('/api/m/chores/households/h1/tasks/t7/undo')
  })
})

describe('una vez con fecha opcional (#173)', () => {
  const DATED_TASK = task('t5', 'Tender la ropa', {
    icon: '👕', repeat: 'once', interval_days: 0, due_on: '2026-11-27 11:00:00.000Z', done: false, assign_mode: 'fixed', assignee: 'u1',
    assignees: ['u1', 'u2'], rotation: [], turn: '',
  })
  const UNDATED_TASK = task('t7', 'Pintar los radiadores', {
    icon: '🖌️', repeat: 'once', interval_days: 0, due_on: '', done: false, assign_mode: 'fixed', assignee: 'u1', assignees: ['u1'], rotation: [], turn: '',
  })
  const DATED_AGENDA = agenda([
    item('t5', 'Tender la ropa', '2026-11-27', { overdue: true, assign_mode: 'fixed', assignees: ['u1', 'u2'], icon: '👕' }),
    item('t1', 'Sacar la basura', '2026-11-30', { icon: '🗑️' }),
  ])

  async function openNew() {
    renderApp('/h/h1/chores')
    await screen.findByText('Sacar la basura')
    fireEvent.click(screen.getByRole('button', { name: 'Nueva tarea' }))
    const dialog = sheet()
    fireEvent.change(within(dialog).getByLabelText('Título'), { target: { value: 'Tender la ropa' } })
    fireEvent.change(within(dialog).getByLabelText('Se repite'), { target: { value: 'once' } })
    return dialog
  }

  async function openEdit(title: string) {
    renderApp('/h/h1/chores')
    await screen.findByText('Sacar la basura')
    tab('Todas las tareas')
    fireEvent.click(await screen.findByRole('button', { name: `Editar ${title}` }))
    return screen.getByRole('dialog', { name: 'Editar tarea' })
  }

  it('el tipo se llama «Una vez» y la fecha es opcional: sin ella no se manda due_on', async () => {
    setup()
    const create = vi.spyOn(pb.collection('chores_tasks'), 'create').mockResolvedValue(UNDATED_TASK as never)
    const dialog = await openNew()
    expect(within(dialog).getByRole('option', { name: 'Una vez' })).toBeInTheDocument()
    const date = within(dialog).getByLabelText('¿Para cuándo? (opcional)')
    expect(date).toHaveValue('')
    expect(date).toHaveAttribute('type', 'date')
    expect(within(dialog).getByText('Una vez, sin fecha', { selector: 'p' })).toBeInTheDocument()
    fireEvent.click(within(dialog).getByRole('button', { name: 'Guardar' }))
    await waitFor(() => expect(create).toHaveBeenCalled())
    expect(create.mock.calls[0]![0]).not.toHaveProperty('due_on')
  })

  it('alta con fecha: la resume y manda due_on con el día de la casa', async () => {
    setup()
    const create = vi.spyOn(pb.collection('chores_tasks'), 'create').mockResolvedValue(DATED_TASK as never)
    const dialog = await openNew()
    fireEvent.change(within(dialog).getByLabelText('¿Para cuándo? (opcional)'), { target: { value: '2026-12-03' } })
    expect(within(dialog).getByText('Una vez, el jueves, 3 de diciembre', { selector: 'p' })).toBeInTheDocument()
    fireEvent.click(within(dialog).getByRole('button', { name: 'Guardar' }))
    await waitFor(() => expect(create).toHaveBeenCalled())
    expect(create).toHaveBeenCalledWith(expect.objectContaining({ repeat: 'once', due_on: '2026-12-03', assign_mode: 'anyone', rotation: [] }))
    expect(await screen.findByText('Tarea creada.')).toBeInTheDocument()
  })

  it('alta con fecha fuera de rango: error en línea sin enviar', async () => {
    setup()
    const create = vi.spyOn(pb.collection('chores_tasks'), 'create').mockResolvedValue(DATED_TASK as never)
    const dialog = await openNew()
    const date = within(dialog).getByLabelText('¿Para cuándo? (opcional)')
    fireEvent.change(date, { target: { value: '2026-11-29' } })
    fireEvent.click(within(dialog).getByRole('button', { name: 'Guardar' }))
    expect(within(dialog).getByText('La fecha no puede ser anterior a hoy.')).toBeInTheDocument()
    expect(date).toHaveAttribute('aria-invalid', 'true')
    fireEvent.change(date, { target: { value: '2027-12-02' } })
    fireEvent.click(within(dialog).getByRole('button', { name: 'Guardar' }))
    expect(within(dialog).getByText('La fecha no puede ser dentro de más de un año.')).toBeInTheDocument()
    expect(create).not.toHaveBeenCalled()
  })

  it('errores del servidor en línea: su mensaje y, si falla el campo, «La fecha no es válida.»', async () => {
    setup()
    const create = vi.spyOn(pb.collection('chores_tasks'), 'create')
      .mockRejectedValueOnce(apiError(400, 'Las tareas de una vez no pueden ir por turnos.'))
      .mockRejectedValueOnce(apiError(400, 'Failed to create record.', { due_on: { code: 'validation_invalid_date', message: 'x' } }))
    const dialog = await openNew()
    fireEvent.change(within(dialog).getByLabelText('¿Para cuándo? (opcional)'), { target: { value: '2026-12-03' } })
    fireEvent.click(within(dialog).getByRole('button', { name: 'Guardar' }))
    expect(await within(dialog).findByText('Las tareas de una vez no pueden ir por turnos.')).toBeInTheDocument()
    fireEvent.click(within(dialog).getByRole('button', { name: 'Guardar' }))
    expect(await within(dialog).findByText('La fecha no es válida.')).toBeInTheDocument()
    expect(create).toHaveBeenCalledTimes(2)
  })

  it('editar una sin fecha poniéndole fecha manda due_on', async () => {
    setup({ tasks: [task('t1', 'Sacar la basura'), UNDATED_TASK] })
    const update = vi.spyOn(pb.collection('chores_tasks'), 'update').mockResolvedValue(UNDATED_TASK as never)
    const dialog = await openEdit('Pintar los radiadores')
    expect(within(dialog).getByLabelText('¿Para cuándo? (opcional)')).toHaveValue('')
    fireEvent.change(within(dialog).getByLabelText('¿Para cuándo? (opcional)'), { target: { value: '2026-12-05' } })
    fireEvent.click(within(dialog).getByRole('button', { name: 'Guardar cambios' }))
    await waitFor(() => expect(update).toHaveBeenCalledWith('t7', expect.objectContaining({ repeat: 'once', due_on: '2026-12-05' })))
  })

  it('editar una con fecha: sin tocarla no manda due_on (aunque esté atrasada) y «Quitar fecha» manda ""', async () => {
    setup({ tasks: [task('t1', 'Sacar la basura'), DATED_TASK] })
    const update = vi.spyOn(pb.collection('chores_tasks'), 'update').mockResolvedValue(DATED_TASK as never)
    let dialog = await openEdit('Tender la ropa')
    expect(within(dialog).getByLabelText('¿Para cuándo? (opcional)')).toHaveValue('2026-11-27')
    fireEvent.click(within(dialog).getByRole('button', { name: 'Guardar cambios' }))
    await waitFor(() => expect(update).toHaveBeenCalled())
    expect(update.mock.calls[0]![1]).not.toHaveProperty('due_on')
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument())

    fireEvent.click(screen.getByRole('button', { name: 'Editar Tender la ropa' }))
    dialog = screen.getByRole('dialog', { name: 'Editar tarea' })
    const clear = within(dialog).getByRole('button', { name: 'Quitar fecha' })
    expect(clear.className).toContain('min-h-11')
    fireEvent.click(clear)
    expect(within(dialog).getByLabelText('¿Para cuándo? (opcional)')).toHaveValue('')
    expect(within(dialog).getByText('Sin fecha: se hace cuando se pueda.')).toBeInTheDocument()
    fireEvent.click(within(dialog).getByRole('button', { name: 'Guardar cambios' }))
    await waitFor(() => expect(update).toHaveBeenCalledTimes(2))
    expect(update).toHaveBeenLastCalledWith('t5', expect.objectContaining({ repeat: 'once', due_on: '' }))
  })

  it('de repetitiva a una vez con fecha manda due_on', async () => {
    setup({ tasks: [task('t1', 'Sacar la basura')] })
    const update = vi.spyOn(pb.collection('chores_tasks'), 'update').mockResolvedValue(DATED_TASK as never)
    const dialog = await openEdit('Sacar la basura')
    fireEvent.change(within(dialog).getByLabelText('Se repite'), { target: { value: 'once' } })
    fireEvent.change(within(dialog).getByLabelText('¿Para cuándo? (opcional)'), { target: { value: '2026-12-01' } })
    fireEvent.click(within(dialog).getByRole('button', { name: 'Guardar cambios' }))
    await waitFor(() => expect(update).toHaveBeenCalledWith('t1', expect.objectContaining({ repeat: 'once', due_on: '2026-12-01' })))
  })

  it('Todas las tareas: la de una vez con fecha dice su día o que está atrasada', async () => {
    setup({ tasks: [task('t1', 'Sacar la basura'), DATED_TASK, { ...DATED_TASK, id: 't6', title: 'Llamar al fontanero', due_on: '2026-12-02 11:00:00.000Z' }] })
    renderApp('/h/h1/chores')
    await screen.findByText('Sacar la basura')
    tab('Todas las tareas')
    const list = await screen.findByRole('list', { name: 'Todas las tareas' })
    expect(within(list).getByText('Tender la ropa').closest('li')).toHaveTextContent('Una vez · Atrasada · desde el viernes · Anita y Luis')
    expect(within(list).getByText('Llamar al fontanero').closest('li')).toHaveTextContent('Una vez, el miércoles, 2 de diciembre · Anita y Luis')
  })

  it('agenda: atrasada en Hoy; «Hecho» manda su día; el menú solo pospone (sin «Saltar»)', async () => {
    const { send } = setup({ agenda: DATED_AGENDA, tasks: [...TASKS, DATED_TASK] })
    renderApp('/h/h1/chores')
    const rows = within(await screen.findByRole('list', { name: 'Tareas de hoy' })).getAllByRole('listitem')
    expect(rows[0]).toHaveTextContent('Tender la ropa')
    expect(rows[0]).toHaveTextContent('Atrasada · desde el viernes')
    expect(screen.queryByRole('region', { name: 'Sin fecha' })).not.toBeInTheDocument()

    fireEvent.click(within(rows[0]!).getByRole('button', { name: 'Más opciones: Tender la ropa' }))
    const menu = sheet()
    await waitFor(() => expect(within(menu).getByRole('button', { name: 'Editar tarea' })).toBeInTheDocument())
    expect(within(menu).queryByRole('button', { name: 'Saltar esta vez' })).not.toBeInTheDocument()
    expect(within(menu).queryByText(/Saltar cuenta como hecha/)).not.toBeInTheDocument()
    expect(within(menu).getByRole('button', { name: 'Posponer a mañana' })).toBeInTheDocument()
    fireEvent.click(within(menu).getByRole('button', { name: 'Posponer a mañana' }))
    await waitFor(() => expect(actionCalls(send)).toHaveLength(1))
    expect(actionCalls(send)[0]).toEqual(['/api/m/chores/households/h1/tasks/t5/postpone', expect.objectContaining({ body: { due_on: '2026-11-27', to: '2026-12-01' } })])

    fireEvent.click(within(rows[0]!).getByRole('button', { name: 'Hecho: Tender la ropa' }))
    await waitFor(() => expect(actionCalls(send)).toHaveLength(2))
    expect(actionCalls(send)[1]).toEqual(['/api/m/chores/households/h1/tasks/t5/done', expect.objectContaining({ body: { due_on: '2026-11-27' } })])
  })

  it('agenda: un error al posponer una de una vez se ve en el menú', async () => {
    setup({
      agenda: DATED_AGENDA, tasks: [...TASKS, DATED_TASK],
      action: () => {
        throw apiError(400, 'Elige un día a partir de hoy, después de la fecha prevista y como mucho dentro de un año.')
      },
    })
    renderApp('/h/h1/chores')
    const rows = within(await screen.findByRole('list', { name: 'Tareas de hoy' })).getAllByRole('listitem')
    fireEvent.click(within(rows[0]!).getByRole('button', { name: 'Más opciones: Tender la ropa' }))
    fireEvent.click(within(sheet()).getByRole('button', { name: 'Posponer a mañana' }))
    expect(await within(sheet()).findByRole('alert')).toHaveTextContent('Elige un día a partir de hoy, después de la fecha prevista y como mucho dentro de un año.')
  })

  it('widget: la de una vez con fecha de hoy cuenta para hoy', async () => {
    setup({ agenda: agenda([item('t5', 'Tender la ropa', '2026-11-30', { assign_mode: 'fixed', assignees: ['u1'] })]) })
    renderApp('/h/h1')
    expect(await screen.findByText('Queda 1 para hoy.')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Hecho: Tender la ropa' })).toBeInTheDocument()
  })
})
