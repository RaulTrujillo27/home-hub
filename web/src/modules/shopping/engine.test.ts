import 'fake-indexeddb/auto'
import Dexie from 'dexie'
import { waitFor } from '@testing-library/react'
import { ShoppingEngine } from './engine'
import { MemoryStore, openStore, storeName, type Store } from './store'
import { FakeShoppingServer, httpError, offlineError, OTHER_LIST_ID, list, serverItem, SUPER_ID } from './test-helpers'

let online = true
const engines: ShoppingEngine[] = []

async function makeEngine(server: FakeShoppingServer, opts: { store?: Store; householdId?: string; userId?: string } = {}) {
  const userId = opts.userId ?? 'u1'
  const householdId = opts.householdId ?? 'h1'
  const store = opts.store ?? (await openStore(userId, householdId))
  const engine = new ShoppingEngine({ userId, householdId, store, api: server, retryBaseMs: 20, maxRetryMs: 80 })
  engines.push(engine)
  return engine
}

/** Starts and waits for the first sync (send + full reload). */
async function started(server: FakeShoppingServer, opts?: Parameters<typeof makeEngine>[1]) {
  const engine = await makeEngine(server, opts)
  engine.start()
  await engine.sync()
  return engine
}

const view = async (e: ShoppingEngine) => (await e.snapshot()).items
const byName = async (e: ShoppingEngine, name: string) => (await view(e)).find((i) => i.name === name)

function goOffline() {
  online = false
  window.dispatchEvent(new Event('offline'))
}

function goOnline() {
  online = true
  window.dispatchEvent(new Event('online'))
}

beforeEach(() => {
  online = true
  vi.spyOn(navigator, 'onLine', 'get').mockImplementation(() => online)
})

afterEach(async () => {
  for (const e of engines.splice(0)) e.dispose()
  vi.restoreAllMocks()
  for (const name of await Dexie.getDatabaseNames()) await Dexie.delete(name)
})

describe('sin conexión', () => {
  it('añadir, editar, marcar y borrar se ven al momento con indicador de pendiente y sin llamar al servidor', async () => {
    const server = new FakeShoppingServer().seed(serverItem('Pan'))
    const e = await started(server)
    const callsBefore = server.calls.length
    goOffline()

    const id = await e.addItem({ name: 'Leche', list: SUPER_ID })
    expect(id).toMatch(/^[a-z0-9]{15}$/)
    expect(await byName(e, 'Leche')).toMatchObject({ id, pending: 1, checked: false, added_by: 'u1', household: 'h1' })

    await e.updateItem(id, { quantity: 1.5, unit: 'l' })
    await e.toggleChecked(id)
    expect(await byName(e, 'Leche')).toMatchObject({ quantity: 1.5, unit: 'l', checked: true, checked_by: 'u1', pending: 3 })

    const pan = (await byName(e, 'Pan'))!
    await e.deleteItem(pan.id)
    expect(await byName(e, 'Pan')).toBeUndefined()

    const snap = await e.snapshot()
    expect(snap.pending).toBe(4)
    expect(server.calls.length).toBe(callsBefore)
  })

  it('al volver la red envía la cola en orden, sin duplicados, y luego re-sincroniza todo', async () => {
    const server = new FakeShoppingServer()
    const e = await started(server)
    goOffline()
    const a = await e.addItem({ name: 'Leche', list: SUPER_ID })
    await e.addItem({ name: 'Huevos', list: SUPER_ID })
    await e.toggleChecked(a)
    const fetches = server.fetchCount

    goOnline()
    await waitFor(async () => expect((await e.snapshot()).pending).toBe(0))
    await waitFor(() => expect(server.fetchCount).toBeGreaterThan(fetches))

    const sent = server.calls.flat()
    expect(sent.map((o) => [o.type, o.fields?.name ?? o.fields?.checked])).toEqual([
      ['create', 'Leche'],
      ['create', 'Huevos'],
      ['update', true],
    ])
    expect(new Set(sent.map((o) => o.opId)).size).toBe(3)
    expect(server.items.size).toBe(2)
    expect(await byName(e, 'Leche')).toMatchObject({ checked: true, rev: 2 })
    expect((await byName(e, 'Leche'))!.pending).toBeUndefined()
  })

  it('envía por lotes de 100 como máximo, conservando el orden', async () => {
    const server = new FakeShoppingServer()
    const e = await started(server)
    goOffline()
    for (let i = 0; i < 105; i++) await e.addItem({ name: `P${i}`, list: SUPER_ID })
    goOnline()
    await waitFor(async () => expect((await e.snapshot()).pending).toBe(0))
    expect(server.calls.map((c) => c.length)).toEqual([100, 5])
    expect(server.calls.flat().map((o) => o.fields?.name)).toEqual(Array.from({ length: 105 }, (_, i) => `P${i}`))
  })
})

describe('outbox', () => {
  it('un cambio hecho mientras se recarga la lista después de enviar la cola también se envía', async () => {
    // Found by the e2e (#78): the change stayed "Sin enviar" until the next trigger (network, reopening).
    const server = new FakeShoppingServer()
    const e = await started(server)
    const fetchAll = server.fetchAll.bind(server)
    let release: (() => void) | null = null
    vi.spyOn(server, 'fetchAll').mockImplementationOnce(async () => {
      await new Promise<void>((resolve) => (release = resolve))
      return fetchAll()
    })
    const id = await e.addItem({ name: 'Leche', list: SUPER_ID }) // sent, then the reload is held
    await waitFor(() => expect(release).not.toBeNull())
    await e.updateItem(id, { note: 'sin lactosa' }) // queued while reloading
    release!()

    await waitFor(async () => expect((await e.snapshot()).pending).toBe(0), { timeout: 2000 })
    expect(server.calls.flat().map((o) => o.type)).toEqual(['create', 'update'])
    expect(server.items.get(id)).toMatchObject({ note: 'sin lactosa' })
  })

  it('reintenta tras un fallo de red con la misma operación (idempotente, sin duplicar)', async () => {
    const server = new FakeShoppingServer()
    const e = await started(server)
    server.loseNextResponse = true // applied on the server, answer lost
    await e.addItem({ name: 'Leche', list: SUPER_ID })
    await waitFor(() => expect(server.calls.length).toBe(2), { timeout: 2000 })
    await waitFor(async () => expect((await e.snapshot()).pending).toBe(0))
    expect(server.calls[0]![0]!.opId).toBe(server.calls[1]![0]!.opId)
    expect(server.items.size).toBe(1)
    expect((await view(e)).filter((i) => i.name === 'Leche')).toHaveLength(1)
  })

  it('espera cada vez más entre reintentos y avisa mientras tanto', async () => {
    const server = new FakeShoppingServer()
    const e = await started(server)
    server.failNext = [offlineError(), httpError(503)]
    await e.addItem({ name: 'Leche', list: SUPER_ID })
    await waitFor(() => expect(e.getStatus().error).toMatch(/Se reintentará/))
    await waitFor(async () => expect((await e.snapshot()).pending).toBe(0), { timeout: 2000 })
    expect(server.calls.length).toBe(3)
    expect(e.getStatus().error).toBeNull()
  })

  it('un rechazo definitivo sale de la cola con aviso visible, revierte el cambio y no bloquea lo siguiente', async () => {
    const pan = serverItem('Pan', { rev: 3 })
    const server = new FakeShoppingServer().seed(pan)
    const e = await started(server)
    server.refuse = (op) => (op.fields?.quantity === 99 ? 'La cantidad debe estar entre 0 y 99999.' : null)
    goOffline()
    await e.updateItem(pan.id, { quantity: 99 })
    await e.addItem({ name: 'Leche', list: SUPER_ID })
    expect(await byName(e, 'Pan')).toMatchObject({ quantity: 99, pending: 1 })

    goOnline()
    await waitFor(async () => expect((await e.snapshot()).pending).toBe(0))
    const snap = await e.snapshot()
    expect(snap.notices).toEqual([expect.objectContaining({ kind: 'rejected', label: 'Pan', reason: 'La cantidad debe estar entre 0 y 99999.' })])
    expect(await byName(e, 'Pan')).toMatchObject({ quantity: 0 })
    expect(server.items.size).toBe(2)

    await e.dismissNotice(snap.notices[0]!.id!)
    expect((await e.snapshot()).notices).toEqual([])
  })

  it('una petición rechazada entera (400) no se reintenta: sale de la cola con aviso', async () => {
    const server = new FakeShoppingServer()
    const e = await started(server)
    server.failNext = [httpError(400, 'La petición no es válida.')]
    await e.addItem({ name: 'Leche', list: SUPER_ID })
    await waitFor(async () => expect((await e.snapshot()).notices).toHaveLength(1))
    const snap = await e.snapshot()
    expect(snap.pending).toBe(0)
    expect(snap.notices[0]).toMatchObject({ kind: 'rejected', label: 'Leche', reason: 'La petición no es válida.' })
    expect(await byName(e, 'Leche')).toBeUndefined()
  })
})

describe('conflictos', () => {
  it('D1: si otro miembro borró el producto que editaba sin conexión, gana el borrado y se avisa con quién y la copia local', async () => {
    const pan = serverItem('Pan')
    const server = new FakeShoppingServer().seed(pan)
    const e = await started(server)
    goOffline()
    await e.updateItem(pan.id, { note: 'integral' })
    await e.toggleChecked(pan.id)
    // Luis deletes it meanwhile (no realtime event reaches this offline device).
    server.items.delete(pan.id)
    server.tombstones.set(pan.id, 'u2')

    goOnline()
    await waitFor(async () => expect((await e.snapshot()).pending).toBe(0))
    const snap = await e.snapshot()
    expect(snap.notices).toEqual([expect.objectContaining({ kind: 'deleted', label: 'Pan', by: 'u2' })])
    expect(await byName(e, 'Pan')).toBeUndefined()
    // Both operations went in one batch; a single notice for the product.
    expect(server.calls).toHaveLength(1)
  })

  it('marcado gana sobre un desmarcado que no lo había visto', async () => {
    const pan = serverItem('Pan', { checked: true, rev: 2 })
    const server = new FakeShoppingServer().seed(pan)
    const e = await started(server)
    goOffline()
    await e.toggleChecked(pan.id) // uncheck seen at rev 2
    // Another member unchecks and checks again on the server (rev 4).
    Object.assign(server.items.get(pan.id)!, { rev: 4, checked: true, checked_by: 'u2' })
    server.versions.set(pan.id, { checked: 4 })
    expect(await byName(e, 'Pan')).toMatchObject({ checked: false, pending: 1 })

    goOnline()
    await waitFor(async () => expect((await e.snapshot()).pending).toBe(0))
    expect(await byName(e, 'Pan')).toMatchObject({ checked: true, checked_by: 'u2', rev: 4 })
  })

  it('los cambios locales pendientes se mantienen encima de una re-sincronización', async () => {
    const pan = serverItem('Pan')
    const server = new FakeShoppingServer().seed(pan)
    const e = await started(server)
    // A full reload is in flight when the user changes the product offline.
    let release!: () => void
    const gate = new Promise<void>((r) => (release = r))
    const fetchAll = server.fetchAll.bind(server)
    server.fetchAll = async () => {
      await gate
      return fetchAll()
    }
    const reload = e.sync()
    goOffline()
    await e.updateItem(pan.id, { quantity: 2 })
    Object.assign(server.items.get(pan.id)!, { note: 'de molde', rev: 2 })
    release()
    await reload
    expect(await byName(e, 'Pan')).toMatchObject({ quantity: 2, note: 'de molde', rev: 2, pending: 1 })
  })
})

describe('tiempo real', () => {
  it('un evento de otro miembro actualiza la lista sin recargar; los eventos antiguos no pisan los nuevos', async () => {
    const server = new FakeShoppingServer()
    const e = await started(server)
    const leche = serverItem('Leche', { rev: 1 })
    server.remote('create', leche)
    await waitFor(async () => expect(await byName(e, 'Leche')).toBeDefined())

    server.remote('update', { ...leche, checked: true, checked_by: 'u2', rev: 3 })
    await waitFor(async () => expect(await byName(e, 'Leche')).toMatchObject({ checked: true }))
    await e.applyRemoteItem('update', { ...leche, rev: 2 })
    expect(await byName(e, 'Leche')).toMatchObject({ checked: true, rev: 3 })

    server.remote('delete', leche)
    await waitFor(async () => expect(await byName(e, 'Leche')).toBeUndefined())
  })

  it('ignora eventos de otra casa', async () => {
    const server = new FakeShoppingServer()
    const e = await started(server)
    await e.applyRemoteItem('create', serverItem('Ajeno', { household: 'h2' }))
    expect(await byName(e, 'Ajeno')).toBeUndefined()
  })

  it('al reconectar el tiempo real se re-sincroniza todo', async () => {
    const server = new FakeShoppingServer()
    const e = await started(server)
    server.seed(serverItem('Perdido durante el corte'))
    const before = server.fetchCount
    server.handlers!.reconnect()
    await waitFor(async () => expect(await byName(e, 'Perdido durante el corte')).toBeDefined())
    expect(server.fetchCount).toBe(before + 1)
  })

  it('borrar una lista quita sus productos', async () => {
    const server = new FakeShoppingServer()
    server.lists.push(list(OTHER_LIST_ID, 'Farmacia'))
    server.seed(serverItem('Tiritas', { list: OTHER_LIST_ID }))
    const e = await started(server)
    await e.applyRemoteList('delete', list(OTHER_LIST_ID, 'Farmacia'))
    const snap = await e.snapshot()
    expect(snap.lists.map((l) => l.name)).toEqual(['Súper'])
    expect(snap.items).toEqual([])
  })

  it('al cerrar se cancela la suscripción', async () => {
    const server = new FakeShoppingServer()
    const e = await started(server)
    expect(server.handlers).toBeDefined()
    e.dispose()
    expect(server.handlers).toBeUndefined()
  })
})

describe('vaciar marcados', () => {
  it('con conexión usa la ruta del servidor y solo afecta a la lista indicada', async () => {
    const server = new FakeShoppingServer()
    server.lists.push(list(OTHER_LIST_ID, 'Farmacia'))
    server.seed(serverItem('Pan', { checked: true }), serverItem('Leche'), serverItem('Tiritas', { list: OTHER_LIST_ID, checked: true }))
    const e = await started(server)
    expect(await e.clearChecked(SUPER_ID)).toBe(1)
    expect(server.clearCalls).toEqual([SUPER_ID])
    expect((await view(e)).map((i) => i.name).sort()).toEqual(['Leche', 'Tiritas'])
  })

  it('sin conexión se encola como borrados de esos productos', async () => {
    const server = new FakeShoppingServer()
    server.lists.push(list(OTHER_LIST_ID, 'Farmacia'))
    server.seed(serverItem('Pan', { checked: true }), serverItem('Tiritas', { list: OTHER_LIST_ID, checked: true }))
    const e = await started(server)
    goOffline()
    expect(await e.clearChecked(SUPER_ID)).toBe(1)
    expect((await view(e)).map((i) => i.name)).toEqual(['Tiritas'])
    goOnline()
    await waitFor(async () => expect((await e.snapshot()).pending).toBe(0))
    expect(server.clearCalls).toEqual([])
    expect([...server.items.values()].map((i) => i.name)).toEqual(['Tiritas'])
  })
})

describe('higiene de datos locales', () => {
  it('403 (expulsado o módulo desactivado) borra la base local de esa casa', async () => {
    const server = new FakeShoppingServer().seed(serverItem('Pan'))
    const e = await started(server)
    const other = await started(new FakeShoppingServer(), { householdId: 'h2' })
    expect(await Dexie.exists(storeName('u1', 'h1'))).toBe(true)
    server.failNext = [httpError(403, 'No eres miembro de esta casa.')]
    await e.addItem({ name: 'Leche', list: SUPER_ID })
    await waitFor(() => expect(e.getStatus().gone).toBe(true))
    await waitFor(async () => expect(await Dexie.exists(storeName('u1', 'h1'))).toBe(false))
    expect(await Dexie.exists(storeName('u1', 'h2'))).toBe(true)
    expect(other.getStatus().gone).toBe(false)
  })

  it('cada usuario y cada casa tienen su propia base', async () => {
    const s1 = new FakeShoppingServer().seed(serverItem('De la casa 1'))
    const s2 = new FakeShoppingServer()
    s2.lists = [list('listsuper0000h2', 'Súper', { household: 'h2', is_default: true })]
    s2.seed(serverItem('De la casa 2', { household: 'h2', list: 'listsuper0000h2' }))
    const e1 = await started(s1)
    const e2 = await started(s2, { householdId: 'h2' })
    const e3 = await started(new FakeShoppingServer('u9'), { userId: 'u9' })
    expect((await view(e1)).map((i) => i.name)).toEqual(['De la casa 1'])
    expect((await view(e2)).map((i) => i.name)).toEqual(['De la casa 2'])
    expect(storeName('u9', 'h1')).not.toBe(storeName('u1', 'h1'))
    expect(await e3.pendingCount()).toBe(0)
  })

  it('sin espacio en el disco sigue funcionando en memoria y lo indica', async () => {
    const memory = new MemoryStore()
    let fail = true
    const full: Store = Object.assign(Object.create(memory) as MemoryStore, {
      persistent: true,
      tx: <R,>(fn: () => Promise<R>) => {
        if (fail) {
          fail = false
          return Promise.reject(Object.assign(new Error('full'), { name: 'QuotaExceededError' }))
        }
        return memory.tx(fn)
      },
    })
    const server = new FakeShoppingServer()
    const e = await makeEngine(server, { store: full })
    goOffline()
    await e.addItem({ name: 'Leche', list: SUPER_ID })
    expect(e.getStatus().persistent).toBe(false)
    expect(await byName(e, 'Leche')).toMatchObject({ pending: 1 })
  })
})
