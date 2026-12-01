import { appPath, FALLBACK_BODY, FALLBACK_TITLE, openFromNotification, showPush, type ClientsLike, type WindowClientLike } from './handlers'

const ORIGIN = 'https://hub.example.test'

const data = (value: unknown) => ({ json: () => value })
const broken = { json: () => { throw new SyntaxError('Unexpected token') } }

function target() {
  return { showNotification: vi.fn<(title: string, options?: NotificationOptions) => Promise<void>>(async () => {}) }
}

describe('push: siempre muestra una notificación', () => {
  it('con el aviso del servidor: título, cuerpo, etiqueta y ruta de la app', async () => {
    const t = target()
    await showPush(data({ title: 'Casa Pérez · Nuevo evento', body: 'Cena · jue 4 dic, 18:00', url: '/h/abc/calendar', tag: 'event-1' }), ORIGIN, t)
    expect(t.showNotification).toHaveBeenCalledWith('Casa Pérez · Nuevo evento', {
      body: 'Cena · jue 4 dic, 18:00',
      icon: '/icon-192.png',
      tag: 'event-1',
      data: { url: '/h/abc/calendar' },
    })
  })

  it.each([
    ['payload ilegible', broken],
    ['sin datos', null],
    ['JSON que no es un objeto', data('hola')],
    ['objeto sin título', data({ url: '/h/x' })],
    ['título de otro tipo', data({ title: 42, body: ['x'] })],
  ])('%s → «Tienes un aviso nuevo»', async (_name, payload) => {
    const t = target()
    await showPush(payload, ORIGIN, t)
    expect(t.showNotification).toHaveBeenCalledTimes(1)
    const [title, options] = t.showNotification.mock.calls[0]!
    expect(title).toBe(FALLBACK_TITLE)
    expect(options?.body).toBe(FALLBACK_BODY)
  })

  it.each(['https://evil.example/x', '//evil.example/x', 'javascript:alert(1)', '/\\evil.example', '/x/..//evil.example', 7])(
    'una URL que no es de la app (%s) se guarda como "/"',
    async (url) => {
      const t = target()
      await showPush(data({ title: 'Aviso', url }), ORIGIN, t)
      expect(t.showNotification.mock.calls[0]![1]?.data).toEqual({ url: '/' })
    },
  )
})

describe('appPath', () => {
  it.each([
    ['/h/abc/chores', '/h/abc/chores'],
    ['/h/abc?x=1#y', '/h/abc?x=1#y'],
    ['/', '/'],
    ['h/abc', null],
    ['//evil.example', null],
    ['https://hub.example.test/h/abc', null],
    ['/%2e%2e//evil.example', null],
    [undefined, null],
  ])('%s → %s', (input, expected) => {
    expect(appPath(input, ORIGIN)).toBe(expected)
  })
})

function client(url: string, opts: { navigate?: WindowClientLike['navigate'] | null } = {}) {
  const c: WindowClientLike & { focus: ReturnType<typeof vi.fn> } = {
    url,
    focus: vi.fn(async () => c),
    ...(opts.navigate === null ? {} : { navigate: opts.navigate ?? vi.fn(async () => c) }),
  }
  return c
}

function clientsWith(...windows: WindowClientLike[]) {
  return {
    matchAll: vi.fn(async () => windows),
    openWindow: vi.fn(async () => null),
  } satisfies ClientsLike
}

describe('notificationclick: solo rutas propias', () => {
  it('enfoca la ventana que ya está en esa ruta', async () => {
    const there = client(`${ORIGIN}/h/abc/chores`)
    const other = client(`${ORIGIN}/h/abc`)
    const clients = clientsWith(other, there)
    await openFromNotification('/h/abc/chores', ORIGIN, clients)
    expect(there.focus).toHaveBeenCalled()
    expect(other.navigate).not.toHaveBeenCalled()
    expect(clients.openWindow).not.toHaveBeenCalled()
    expect(clients.matchAll).toHaveBeenCalledWith({ type: 'window', includeUncontrolled: true })
  })

  it('lleva a la ruta una ventana abierta de la app y la enfoca', async () => {
    const open = client(`${ORIGIN}/h/abc`)
    const clients = clientsWith(open)
    await openFromNotification('/h/abc/calendar', ORIGIN, clients)
    expect(open.navigate).toHaveBeenCalledWith(`${ORIGIN}/h/abc/calendar`)
    expect(open.focus).toHaveBeenCalled()
    expect(clients.openWindow).not.toHaveBeenCalled()
  })

  it('sin ventanas de la app abre una nueva (las de otros orígenes no cuentan)', async () => {
    const foreign = client('https://evil.example/h/abc/shopping')
    const clients = clientsWith(foreign)
    await openFromNotification('/h/abc/shopping', ORIGIN, clients)
    expect(foreign.focus).not.toHaveBeenCalled()
    expect(foreign.navigate).not.toHaveBeenCalled()
    expect(clients.openWindow).toHaveBeenCalledWith(`${ORIGIN}/h/abc/shopping`)
  })

  it('si la ventana no se deja llevar, abre una nueva', async () => {
    const stuck = client(`${ORIGIN}/`, { navigate: vi.fn(async () => null) })
    const failing = client(`${ORIGIN}/admin`, { navigate: vi.fn(async () => { throw new TypeError('not controlled') }) })
    const clients = clientsWith(stuck, failing, client(`${ORIGIN}/login`, { navigate: null }))
    await openFromNotification('/h/abc', ORIGIN, clients)
    expect(clients.openWindow).toHaveBeenCalledWith(`${ORIGIN}/h/abc`)
  })

  it.each(['https://evil.example/', '//evil.example/x', 'javascript:alert(1)', undefined])('rechaza %s y abre el inicio de la app', async (url) => {
    const clients = clientsWith()
    await openFromNotification(url, ORIGIN, clients)
    expect(clients.openWindow).toHaveBeenCalledTimes(1)
    expect(clients.openWindow).toHaveBeenCalledWith(`${ORIGIN}/`)
  })
})
