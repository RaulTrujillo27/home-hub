import 'fake-indexeddb/auto'
import Dexie from 'dexie'
import { act, cleanup, fireEvent, screen, waitFor, within } from '@testing-library/react'
import { logout } from '../../core/auth/session'
import { pb } from '../../lib/pb'
import { queryClient } from '../../lib/queryClient'
import { mockActivity, mockHubSend, moduleItem, renderApp, signIn } from '../../test/utils'
import { modules } from '../index'
import { serverApi, type ShoppingApi } from './api'
import { acquireEngine, closeEngines, releaseEngine, setShoppingApi } from './registry'
import { storeName } from './store'
import { FakeShoppingServer, httpError, list, OTHER_LIST_ID, serverItem, SUPER_ID } from './test-helpers'

const casa = (id: string, name: string) => ({ id, collectionId: 'c', collectionName: 'households', name, icon: '🏡', timezone: 'Europe/Madrid', currency: 'EUR' })
const ana = { id: 'u1', email: 'ana@example.com', name: 'Ana' }
const luis = { id: 'u2', name: 'Luis' }

let online = true

/** One fake server per household behind the engine's API. */
function servers(byHousehold: Record<string, FakeShoppingServer>): ShoppingApi {
  const pick = (h: string) => byHousehold[h]!
  return {
    sync: (h, ops) => pick(h).sync(h, ops),
    clearChecked: (h, l) => pick(h).clearChecked(h, l),
    fetchAll: (h) => pick(h).fetchAll(),
    subscribe: (h, handlers) => pick(h).subscribe(h, handlers),
  }
}

function setup(server = new FakeShoppingServer(), extra: Record<string, FakeShoppingServer> = {}) {
  signIn(ana)
  vi.spyOn(pb.collection('memberships'), 'getFullList').mockImplementation((async (opts?: { filter?: string }) => {
    const h = /"(h\d)"/.exec(opts?.filter ?? '')?.[1] ?? 'h1'
    return [
      { id: 'm1', user: 'u1', household: h, role: 'member', nickname: 'Anita', relation: '', color: '#2563EB', expand: { user: ana } },
      { id: 'm2', user: 'u2', household: h, role: 'member', nickname: '', relation: '', color: '#FDE68A', expand: { user: luis } },
    ]
  }) as never)
  vi.spyOn(pb.collection('households'), 'getOne').mockImplementation((async (id: string) => casa(id, id === 'h1' ? 'Casa Pérez' : 'Casa Playa')) as never)
  mockActivity()
  mockHubSend({ h1: [moduleItem('shopping', true)], h2: [moduleItem('shopping', true)] })
  setShoppingApi(servers({ h1: server, ...extra }))
  return server
}

function setOnline(value: boolean) {
  online = value
  act(() => {
    window.dispatchEvent(new Event(value ? 'online' : 'offline'))
  })
}

const addInput = () => screen.getByRole('textbox', { name: 'Añadir producto' })
function add(name: string) {
  fireEvent.change(addInput(), { target: { value: name } })
  fireEvent.click(screen.getByRole('button', { name: 'Añadir' }))
}
const row = (name: string) => screen.getByRole('checkbox', { name: `Marcar ${name}` }).closest('li')!
const ready = (name: string) => screen.findByRole('checkbox', { name: `Marcar ${name}` })

beforeEach(() => {
  online = true
  vi.spyOn(navigator, 'onLine', 'get').mockImplementation(() => online)
})

afterEach(async () => {
  cleanup()
  closeEngines()
  setShoppingApi(serverApi)
  vi.restoreAllMocks()
  pb.authStore.clear()
  queryClient.clear()
  localStorage.clear()
  for (const name of await Dexie.getDatabaseNames()) await Dexie.delete(name)
})

describe('registro', () => {
  it('la lista de la compra está registrada con su manifiesto completo', () => {
    const m = modules.find((x) => x.id === 'shopping')
    expect(m).toMatchObject({ name: 'Lista de la compra', icon: '🛒', dependencies: [] })
    expect(m?.Widget).toBeDefined()
    expect(m?.pendingChanges).toBeDefined()
    expect(m?.description).toBeTruthy()
  })
})

describe('pantalla de la lista', () => {
  it('datos: agrupa por categoría en el orden de la casa, marcados al final con quién y la hora de la casa', async () => {
    const server = setup().seed(
      serverItem('Lejía', { category: 'cleaning' }),
      serverItem('Manzanas', { category: 'fruit_veg', quantity: 1.5, unit: 'kg' }),
      serverItem('Yogur', { category: 'dairy_eggs', checked: true, checked_by: 'u2', checked_at: '2026-11-28 17:05:00.000Z' }),
    )
    server.order = ['cleaning', 'fruit_veg', 'meat_fish', 'dairy_eggs', 'bakery', 'pantry', 'frozen', 'drinks', 'hygiene', 'other']
    renderApp('/h/h1/shopping')
    expect(await screen.findByRole('heading', { name: 'Lista de la compra' })).toBeInTheDocument()
    await ready('Manzanas')
    const groups = screen.getAllByRole('heading', { level: 3 }).map((h) => h.textContent)
    expect(groups).toEqual(['Limpieza', 'Frutas y verduras', 'Marcados (1)'])
    expect(row('Manzanas')).toHaveTextContent('1,5 kg')
    const yogur = row('Yogur')
    expect(yogur).toHaveTextContent('Marcado por Luis')
    // 17:05 UTC is 18:05 in Madrid.
    expect(within(yogur).getByText(/18:05/).tagName).toBe('TIME')
    expect(screen.getByRole('checkbox', { name: 'Marcar Yogur' })).toBeChecked()
  })

  it('cada producto pendiente muestra quién lo añadió; los marcados solo quién los marcó', async () => {
    setup().seed(
      serverItem('Pan', { added_by: 'u1' }),
      serverItem('Leche', { added_by: 'u2' }),
      serverItem('Yogur', { added_by: 'u1', checked: true, checked_by: 'u2', checked_at: '2026-11-28 17:05:00.000Z' }),
    )
    renderApp('/h/h1/shopping')
    await ready('Pan')
    expect(row('Pan')).toHaveTextContent(/Añadido por Anita/)
    expect(row('Leche')).toHaveTextContent('Añadido por Luis')
    expect(row('Yogur')).toHaveTextContent('Marcado por Luis')
    expect(row('Yogur')).not.toHaveTextContent('Añadido por')
  })

  it('carga: esqueleto mientras llega la lista', async () => {
    setup().hangFetch = true
    renderApp('/h/h1/shopping')
    expect(await screen.findByText('Cargando la lista…')).toBeInTheDocument()
  })

  it('vacío: invita a añadir', async () => {
    setup()
    renderApp('/h/h1/shopping')
    expect(await screen.findByRole('heading', { name: 'La lista está vacía' })).toBeInTheDocument()
  })

  it('error sin copia local: aviso en línea con Reintentar', async () => {
    const server = setup()
    server.fetchError = httpError(503)
    renderApp('/h/h1/shopping')
    expect(await screen.findByText(/No se ha podido actualizar la lista/)).toBeInTheDocument()
    server.fetchError = null
    fireEvent.click(screen.getByRole('button', { name: 'Reintentar' }))
    expect(await screen.findByRole('heading', { name: 'La lista está vacía' })).toBeInTheDocument()
  })

  it('sin conexión y sin copia local: explica que hace falta abrirla una vez con red', async () => {
    online = false
    setup()
    renderApp('/h/h1/shopping')
    expect(await screen.findByText(/Este dispositivo aún no tiene una copia de la lista/)).toBeInTheDocument()
  })

  it('sin conexión se puede añadir, marcar, editar y borrar; se ve al instante como pendiente y se envía al volver la red', async () => {
    const server = setup().seed(serverItem('Pan', { category: 'bakery' }))
    renderApp('/h/h1/shopping')
    await ready('Pan')
    setOnline(false)
    expect(screen.getByText(/los cambios se guardan en este dispositivo/)).toBeInTheDocument()

    add('Leche')
    await ready('Leche')
    expect(row('Leche')).toHaveTextContent('Sin enviar')
    expect(screen.getByText('Leche: añadido.')).toHaveAttribute('aria-live', 'polite')
    expect(await screen.findByText(/1 cambio sin enviar/)).toBeInTheDocument()

    fireEvent.click(screen.getByRole('checkbox', { name: 'Marcar Leche' }))
    await waitFor(() => expect(screen.getByRole('checkbox', { name: 'Marcar Leche' })).toBeChecked())
    expect(screen.getByText('Leche: marcado.')).toBeInTheDocument()

    fireEvent.click(screen.getByRole('button', { name: 'Editar Pan' }))
    const dialog = screen.getByRole('dialog', { name: 'Editar producto' })
    fireEvent.change(within(dialog).getByLabelText('Cantidad'), { target: { value: '1,5' } })
    fireEvent.change(within(dialog).getByLabelText('Unidad'), { target: { value: 'kg' } })
    fireEvent.click(within(dialog).getByRole('button', { name: 'Guardar' }))
    await waitFor(() => expect(row('Pan')).toHaveTextContent('1,5 kg'))
    expect(row('Pan')).toHaveTextContent('Sin enviar')

    expect(server.calls).toEqual([])
    setOnline(true)
    await screen.findByText('Todo guardado')
    expect(server.calls.flat().map((o) => o.type)).toEqual(['create', 'update', 'update'])
    expect(server.items.get([...server.items.keys()][0]!)).toMatchObject({ name: 'Pan', quantity: 1.5, unit: 'kg' })
    expect(screen.queryByText('Sin enviar')).not.toBeInTheDocument()
  })

  it('borrar un producto pide confirmación', async () => {
    const pan = serverItem('Pan')
    const server = setup().seed(pan)
    renderApp('/h/h1/shopping')
    fireEvent.click(await screen.findByRole('button', { name: 'Editar Pan' }))
    fireEvent.click(within(screen.getByRole('dialog')).getByRole('button', { name: 'Borrar producto' }))
    fireEvent.click(within(screen.getByRole('dialog', { name: '¿Borrar «Pan»?' })).getByRole('button', { name: 'Sí, borrar' }))
    await waitFor(() => expect(server.items.has(pan.id)).toBe(false))
    expect(screen.queryByRole('checkbox', { name: 'Marcar Pan' })).not.toBeInTheDocument()
  })

  it('un cambio de otro miembro llega en tiempo real sin recargar', async () => {
    const server = setup()
    renderApp('/h/h1/shopping')
    await screen.findByRole('heading', { name: 'La lista está vacía' })
    await waitFor(() => expect(server.handlers).toBeDefined())
    act(() => server.remote('create', serverItem('Café', { category: 'pantry' })))
    expect(await ready('Café')).toBeInTheDocument()
  })

  it('D1: si otro miembro borró lo que cambiaste sin conexión, se avisa con su nombre', async () => {
    const pan = serverItem('Pan')
    const server = setup().seed(pan)
    renderApp('/h/h1/shopping')
    await ready('Pan')
    setOnline(false)
    fireEvent.click(screen.getByRole('checkbox', { name: 'Marcar Pan' }))
    await screen.findByText(/1 cambio sin enviar/)
    server.items.delete(pan.id)
    server.tombstones.set(pan.id, 'u2')
    setOnline(true)
    const notices = await screen.findByRole('alert', { name: 'Avisos de la lista' })
    expect(notices).toHaveTextContent('Luis borró «Pan».')
    fireEvent.click(within(notices).getByRole('button', { name: 'Cerrar aviso sobre Pan' }))
    await waitFor(() => expect(screen.queryByRole('alert', { name: 'Avisos de la lista' })).not.toBeInTheDocument())
  })

  it('autocompletado con sugerencias de la casa (D8) y aviso si ya está pendiente (D7)', async () => {
    const server = setup().seed(serverItem('Pan'))
    server.suggestions = [{ id: 's1', name: 'Leche desnatada', name_key: 'leche desnatada', category: 'dairy_eggs', unit: 'l', uses: 3, last_used: '' }]
    renderApp('/h/h1/shopping')
    await ready('Pan')

    fireEvent.change(addInput(), { target: { value: 'lech' } })
    const suggestions = screen.getByRole('list', { name: 'Sugerencias' })
    fireEvent.click(within(suggestions).getByRole('button', { name: 'Añadir Leche desnatada' }))
    expect(await screen.findByRole('heading', { name: 'Lácteos y huevos' })).toBeInTheDocument()
    expect(row('Leche desnatada')).toHaveTextContent('l')

    fireEvent.change(addInput(), { target: { value: ' pan ' } })
    expect(screen.getByText('Ya está en la lista: Pan.')).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'Cambiar la cantidad' }))
    expect(screen.getByRole('dialog', { name: 'Editar producto' })).toBeInTheDocument()
  })

  it('«Más detalles» (plegado por defecto) permite añadir con cantidad, unidad, categoría y nota', async () => {
    const server = setup().seed(serverItem('Pan'))
    renderApp('/h/h1/shopping')
    await ready('Pan')

    const toggle = screen.getByRole('button', { name: 'Más detalles' })
    expect(toggle).toHaveAttribute('aria-expanded', 'false')
    expect(screen.queryByLabelText('Cantidad')).not.toBeInTheDocument()
    fireEvent.click(toggle)
    expect(toggle).toHaveAttribute('aria-expanded', 'true')

    fireEvent.change(screen.getByLabelText('Cantidad'), { target: { value: '1,5' } })
    fireEvent.change(screen.getByLabelText('Unidad'), { target: { value: 'kg' } })
    fireEvent.change(screen.getByLabelText('Categoría'), { target: { value: 'dairy_eggs' } })
    fireEvent.change(screen.getByLabelText('Nota'), { target: { value: 'sin lactosa' } })
    add('Queso')
    await ready('Queso')
    expect(row('Queso')).toHaveTextContent('1,5 kg')
    expect(row('Queso')).toHaveTextContent('sin lactosa')
    expect(await screen.findByRole('heading', { name: 'Lácteos y huevos' })).toBeInTheDocument()
    // After adding, the details are cleared and the next product starts clean.
    expect(addInput()).toHaveValue('')
    expect(screen.getByLabelText('Cantidad')).toHaveValue('')
    expect(screen.getByLabelText('Nota')).toHaveValue('')
    await screen.findByText('Todo guardado')
    const created = [...server.items.values()].find((i) => i.name === 'Queso')
    expect(created).toMatchObject({ quantity: 1.5, unit: 'kg', category: 'dairy_eggs', note: 'sin lactosa' })
  })

  it('«Más detalles»: una cantidad inválida se avisa en línea y no se añade', async () => {
    setup().seed(serverItem('Pan'))
    renderApp('/h/h1/shopping')
    await ready('Pan')
    fireEvent.click(screen.getByRole('button', { name: 'Más detalles' }))
    fireEvent.change(screen.getByLabelText('Cantidad'), { target: { value: 'abc' } })
    add('Queso')
    expect(screen.getByRole('alert')).toHaveTextContent('La cantidad debe ser un número')
    expect(screen.queryByRole('checkbox', { name: 'Marcar Queso' })).not.toBeInTheDocument()
  })

  it('«Vaciar marcados» pide confirmación y solo afecta a la lista actual', async () => {
    const server = setup()
    server.lists.push(list(OTHER_LIST_ID, 'Farmacia'))
    server.seed(serverItem('Pan', { checked: true, checked_by: 'u1', checked_at: '2026-11-28 10:00:00.000Z' }), serverItem('Tiritas', { list: OTHER_LIST_ID, checked: true }))
    renderApp('/h/h1/shopping')
    await ready('Pan')
    expect(screen.getByRole('combobox', { name: 'Lista' })).toHaveValue(SUPER_ID)
    fireEvent.click(screen.getByRole('button', { name: 'Vaciar marcados' }))
    const dialog = screen.getByRole('dialog', { name: '¿Vaciar los marcados de «Súper»?' })
    fireEvent.click(within(dialog).getByRole('button', { name: 'Sí, vaciar' }))
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument())
    expect(server.clearCalls).toEqual([SUPER_ID])
    expect([...server.items.values()].map((i) => i.name)).toEqual(['Tiritas'])
    expect(screen.getByText('Se ha quitado 1 producto marcado.')).toBeInTheDocument()

    fireEvent.change(screen.getByRole('combobox', { name: 'Lista' }), { target: { value: OTHER_LIST_ID } })
    expect(await ready('Tiritas')).toBeInTheDocument()
  })

  it('objetivos táctiles de al menos 44 px en casilla, editar y añadir', async () => {
    setup().seed(serverItem('Pan'))
    renderApp('/h/h1/shopping')
    const box = await screen.findByRole('checkbox', { name: 'Marcar Pan' })
    expect(box.closest('label')).toHaveClass('size-12')
    expect(screen.getByRole('button', { name: 'Editar Pan' })).toHaveClass('size-11')
    expect(screen.getByRole('button', { name: 'Añadir' })).toHaveClass('min-h-11')
    expect(addInput()).toHaveClass('min-h-11')
  })
})

describe('widget del panel (D6)', () => {
  it('pendientes de Súper y añadir rápido, también sin conexión', async () => {
    setup().seed(serverItem('Pan'), serverItem('Leche'), serverItem('Café', { checked: true }))
    renderApp('/h/h1')
    expect(await screen.findByText(/productos pendientes en Súper/)).toHaveTextContent('2 productos pendientes en Súper')
    setOnline(false)
    fireEvent.change(screen.getByRole('textbox', { name: 'Añadir a Súper' }), { target: { value: 'Huevos' } })
    fireEvent.click(screen.getByRole('button', { name: 'Añadir' }))
    await waitFor(() => expect(screen.getByText(/productos pendientes en Súper/)).toHaveTextContent('3 productos pendientes'))
    expect(screen.getByText(/1 cambio sin enviar/)).toBeInTheDocument()
    expect(screen.getByRole('link', { name: 'Abrir la lista' })).toHaveAttribute('href', '/h/h1/shopping')
  })

  it('vacío: nada pendiente', async () => {
    setup()
    renderApp('/h/h1')
    expect(await screen.findByText('Nada pendiente en Súper.')).toBeInTheDocument()
  })

  it('carga', async () => {
    setup().hangFetch = true
    renderApp('/h/h1')
    expect(await screen.findByText('Cargando la lista…')).toBeInTheDocument()
  })

  it('error: aviso en línea con Reintentar', async () => {
    setup().fetchError = httpError(503)
    renderApp('/h/h1')
    expect(await screen.findByText(/No se ha podido actualizar la lista/)).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Reintentar' })).toBeInTheDocument()
  })
})

describe('higiene de datos locales', () => {
  it('cambiar de casa no muestra los datos de la anterior', async () => {
    const s2 = new FakeShoppingServer()
    s2.lists = [list('listsuper0000h2', 'Súper', { household: 'h2', is_default: true })]
    s2.seed(serverItem('De la playa', { household: 'h2', list: 'listsuper0000h2' }))
    setup(new FakeShoppingServer().seed(serverItem('De la ciudad')), { h2: s2 })
    const router = renderApp('/h/h1/shopping')
    await ready('De la ciudad')
    await act(() => router.navigate({ to: '/h/$householdId/$moduleId', params: { householdId: 'h2', moduleId: 'shopping' } }))
    expect(await ready('De la playa')).toBeInTheDocument()
    expect(screen.queryByText('De la ciudad', { exact: false })).not.toBeInTheDocument()
  })

  it('403 al enviar (expulsado o módulo desactivado) borra la base local de esa casa', async () => {
    const server = setup()
    renderApp('/h/h1/shopping')
    await screen.findByRole('heading', { name: 'La lista está vacía' })
    server.failNext = [httpError(403, 'No tienes acceso.')]
    add('Leche')
    expect(await screen.findByRole('heading', { name: 'Ya no tienes acceso a esta lista' })).toBeInTheDocument()
    await waitFor(async () => expect(await Dexie.getDatabaseNames()).not.toContain(storeName('u1', 'h1')))
  })

  it('D10: cerrar sesión con cambios sin enviar avisa (Cancelar / Cerrar igualmente) y borra los datos locales', async () => {
    setup()
    renderApp('/h/h1/shopping')
    await screen.findByRole('heading', { name: 'La lista está vacía' })
    setOnline(false)
    add('Leche')
    await screen.findByText(/1 cambio sin enviar/)

    const openMenu = () => fireEvent.click(within(screen.getByRole('banner')).getByRole('button', { name: 'Menú de perfil' }))
    openMenu()
    fireEvent.click(screen.getByRole('menuitem', { name: 'Cerrar sesión' }))
    const dialog = await screen.findByRole('dialog', { name: '¿Cerrar sesión?' })
    expect(dialog).toHaveTextContent('Tienes 1 cambio sin enviar; si cierras sesión se perderán.')
    fireEvent.click(within(dialog).getByRole('button', { name: 'Cancelar' }))
    expect(pb.authStore.isValid).toBe(true)
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()

    fireEvent.click(screen.getByRole('menuitem', { name: 'Cerrar sesión' }))
    fireEvent.click(within(await screen.findByRole('dialog', { name: '¿Cerrar sesión?' })).getByRole('button', { name: 'Cerrar igualmente' }))
    await waitFor(() => expect(pb.authStore.isValid).toBe(false))
    await waitFor(async () => expect((await Dexie.getDatabaseNames()).filter((n) => n.startsWith('hub-shopping-u1'))).toEqual([]))
  })

  it('cerrar sesión sin cambios pendientes no pregunta', async () => {
    setup()
    renderApp('/h/h1/shopping')
    await screen.findByText('Todo guardado')
    fireEvent.click(within(screen.getByRole('banner')).getByRole('button', { name: 'Menú de perfil' }))
    fireEvent.click(screen.getByRole('menuitem', { name: 'Cerrar sesión' }))
    await waitFor(() => expect(pb.authStore.isValid).toBe(false))
    expect(screen.queryByRole('dialog', { name: '¿Cerrar sesión?' })).not.toBeInTheDocument()
  })

  describe('navegadores sin indexedDB.databases() (Firefox < 126, algunas WebView)', () => {
    let original: IDBFactory['databases'] | undefined
    beforeEach(() => {
      original = indexedDB.databases
      Object.defineProperty(indexedDB, 'databases', { value: undefined, configurable: true })
    })
    afterEach(() => {
      delete (indexedDB as { databases?: unknown }).databases
      if (indexedDB.databases !== original) Object.defineProperty(indexedDB, 'databases', { value: original, configurable: true })
    })

    async function storeWithPending(userId: string) {
      setShoppingApi(new FakeShoppingServer(userId))
      online = false
      const engine = await acquireEngine(userId, 'h1')
      await engine.addItem({ name: 'Leche', list: SUPER_ID })
      releaseEngine(engine)
      expect(await Dexie.getDatabaseNames()).toContain(storeName(userId, 'h1'))
    }

    it('cerrar sesión borra igualmente las bases de la lista del usuario', async () => {
      signIn(ana)
      await storeWithPending('u1')
      await logout()
      await waitFor(async () => expect(await Dexie.getDatabaseNames()).not.toContain(storeName('u1', 'h1')))
    })

    it('entrar con otro usuario borra las bases del anterior', async () => {
      signIn(ana)
      await storeWithPending('u1')
      signIn(luis)
      await waitFor(async () => expect(await Dexie.getDatabaseNames()).not.toContain(storeName('u1', 'h1')))
    })
  })

  it('si comprobar los cambios pendientes se queda colgado, a los 3 s pregunta igualmente', async () => {
    setup()
    renderApp('/h/h1/shopping')
    await screen.findByText('Todo guardado')
    const shopping = modules.find((m) => m.id === 'shopping')!
    vi.spyOn(shopping, 'pendingChanges').mockReturnValue(new Promise(() => {}))
    vi.useFakeTimers({ shouldAdvanceTime: true })
    try {
      fireEvent.click(within(screen.getByRole('banner')).getByRole('button', { name: 'Menú de perfil' }))
      fireEvent.click(screen.getByRole('menuitem', { name: 'Cerrar sesión' }))
      await act(async () => {
        await vi.advanceTimersByTimeAsync(3100)
      })
      const dialog = await screen.findByRole('dialog', { name: '¿Cerrar sesión?' })
      expect(dialog).toHaveTextContent('No se ha podido comprobar si tienes cambios sin enviar')
      expect(pb.authStore.isValid).toBe(true)
    } finally {
      vi.useRealTimers()
    }
  })
})
