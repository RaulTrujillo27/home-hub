import { pb } from '../../lib/pb'
import { registerNativePush, type PushPlatform } from '../../lib/native'
import { queryClient } from '../../lib/queryClient'
import { apiError, signIn } from '../../test/utils'
import { forgetHashSecret, logout, refreshSession, safeRedirect, takeHashSecret } from './session'

afterEach(() => {
  registerNativePush(null)
  vi.useRealTimers()
  vi.unstubAllGlobals()
  vi.restoreAllMocks()
  pb.authStore.clear()
  forgetHashSecret()
  window.history.replaceState(null, '', '/')
})

describe('safeRedirect', () => {
  it.each([
    ['/h/abc?x=1', '/h/abc?x=1'],
    [undefined, '/'],
    ['', '/'],
    ['https://evil.example/', '/'],
    ['//evil.example/x', '/'],
    ['/\\evil.example', '/'],
    ['javascript:alert(1)', '/'],
    ['/login?redirect=/x', '/'],
    ['/join', '/'],
    ['/x/..//evil.example', '/'],
    ['/.//evil.example', '/'],
    ['/%2e%2e//evil.example', '/'],
  ])('%s → %s', (input, expected) => {
    expect(safeRedirect(input)).toBe(expected)
  })
})

describe('takeHashSecret', () => {
  it('lee el fragmento, lo borra de la URL y lo recuerda en memoria', () => {
    window.history.replaceState(null, '', '/join?a=1#c0de%2Dx')
    expect(takeHashSecret()).toBe('c0de-x')
    expect(window.location.hash).toBe('')
    expect(window.location.href).not.toContain('c0de')
    expect(window.location.search).toBe('?a=1')
    // A second read (StrictMode remount) still gets it, from memory only.
    expect(takeHashSecret()).toBe('c0de-x')
    expect(JSON.stringify({ ...localStorage })).not.toContain('c0de')
  })

  it('sin fragmento devuelve cadena vacía', () => {
    window.history.replaceState(null, '', '/access')
    expect(takeHashSecret()).toBe('')
  })
})

describe('logout', () => {
  it('limpia sesión, caché de queries, IndexedDB y caches con datos de usuario', async () => {
    signIn()
    queryClient.setQueryData(['x'], 1)
    const deleteDatabase = vi.fn(() => {
      const req = {} as IDBOpenDBRequest
      setTimeout(() => req.onsuccess?.({} as Event))
      return req
    })
    vi.stubGlobal('indexedDB', { databases: async () => [{ name: 'shopping' }, { name: 'other' }], deleteDatabase })
    const del = vi.fn(async () => true)
    vi.stubGlobal('caches', { keys: async () => ['workbox-precache-v2-x', 'api-data'], delete: del })

    await logout()

    expect(pb.authStore.isValid).toBe(false)
    expect(queryClient.getQueryData(['x'])).toBeUndefined()
    expect(deleteDatabase).toHaveBeenCalledWith('shopping')
    expect(deleteDatabase).toHaveBeenCalledWith('other')
    expect(del).toHaveBeenCalledWith('api-data')
    expect(del).not.toHaveBeenCalledWith('workbox-precache-v2-x')
  })

  it('borra lo guardado de la sesión (última casa) y conserva las preferencias del dispositivo', async () => {
    signIn()
    localStorage.setItem('hub.lastHousehold', 'h1')
    localStorage.setItem('hub.device.installNoticeDismissed', '1')
    await logout()
    expect(localStorage.getItem('hub.lastHousehold')).toBeNull()
    expect(localStorage.getItem('hub.device.installNoticeDismissed')).toBe('1')
    localStorage.clear()
  })

  it('tolera que no existan IndexedDB ni caches', async () => {
    signIn()
    vi.stubGlobal('indexedDB', undefined)
    vi.stubGlobal('caches', undefined)
    await expect(logout()).resolves.toBeUndefined()
    expect(pb.authStore.isValid).toBe(false)
  })

  it('tolera fallos al borrar', async () => {
    signIn()
    vi.stubGlobal('indexedDB', { databases: async () => { throw new Error('x') } })
    vi.stubGlobal('caches', { keys: async () => { throw new Error('y') } })
    await expect(logout()).resolves.toBeUndefined()
  })
})

const SUB = { endpoint: 'https://fcm.googleapis.com/fcm/send/abc', keys: { p256dh: 'p', auth: 'a' } }

/** A subscribed device; `log` records the order of push and cleanup steps. */
function pushDevice(log: string[], subscribed = true) {
  const platform = {
    support: () => 'supported' as const,
    permission: () => 'granted' as const,
    requestPermission: vi.fn(async () => 'granted' as const),
    current: vi.fn(async () => (subscribed ? SUB : null)),
    subscribe: vi.fn(async () => SUB),
    unsubscribe: vi.fn(async () => {
      log.push('unsubscribe')
    }),
  } satisfies PushPlatform
  registerNativePush(platform)
  return platform
}

describe('logout con avisos activados en el dispositivo', () => {
  it('borra la suscripción en el servidor con la sesión todavía activa y luego la desuscribe', async () => {
    signIn()
    const log: string[] = []
    const device = pushDevice(log)
    const send = vi.spyOn(pb, 'send').mockImplementation((async () => {
      log.push(pb.authStore.isValid ? 'delete with session' : 'delete without session')
    }) as never)
    const off = pb.authStore.onChange(() => log.push('authStore cleared'))

    await logout()
    off()

    expect(send).toHaveBeenCalledWith('/api/hub/push/subscriptions', { method: 'DELETE', body: { endpoint: SUB.endpoint }, requestKey: null })
    expect(device.unsubscribe).toHaveBeenCalled()
    expect(log).toEqual(['delete with session', 'unsubscribe', 'authStore cleared'])
    expect(pb.authStore.isValid).toBe(false)
  })

  it.each([
    ['falla el servidor', apiError(500, 'x')],
    ['no hay conexión', apiError(0, 'Failed to fetch')],
  ])('si %s, desuscribe igual y el resto de la limpieza sigue igual', async (_name, err) => {
    signIn()
    const log: string[] = []
    const device = pushDevice(log)
    vi.spyOn(pb, 'send').mockRejectedValue(err)
    queryClient.setQueryData(['x'], 1)
    localStorage.setItem('hub.lastHousehold', 'h1')
    const del = vi.fn(async () => true)
    vi.stubGlobal('caches', { keys: async () => ['api-data'], delete: del })

    await expect(logout()).resolves.toBeUndefined()

    expect(device.unsubscribe).toHaveBeenCalled()
    expect(pb.authStore.isValid).toBe(false)
    expect(queryClient.getQueryData(['x'])).toBeUndefined()
    expect(localStorage.getItem('hub.lastHousehold')).toBeNull()
    expect(del).toHaveBeenCalledWith('api-data')
  })

  it('no espera más de 3 s a un servidor que no responde', async () => {
    vi.useFakeTimers()
    signIn()
    const device = pushDevice([])
    vi.spyOn(pb, 'send').mockReturnValue(new Promise(() => {}) as never)
    const done = vi.fn()
    void logout().then(done)

    await vi.advanceTimersByTimeAsync(2_900)
    expect(done).not.toHaveBeenCalled()
    await vi.advanceTimersByTimeAsync(200)
    expect(done).toHaveBeenCalled()
    expect(device.unsubscribe).toHaveBeenCalled()
    expect(pb.authStore.isValid).toBe(false)
  })

  it('termina aunque el navegador falle al desuscribir', async () => {
    signIn()
    const device = pushDevice([])
    device.unsubscribe.mockRejectedValue(new DOMException('x', 'AbortError'))
    vi.spyOn(pb, 'send').mockResolvedValue(undefined as never)
    await expect(logout()).resolves.toBeUndefined()
    expect(pb.authStore.isValid).toBe(false)
  })

  it('sin suscripción en el dispositivo no llama al servidor', async () => {
    signIn()
    const device = pushDevice([], false)
    const send = vi.spyOn(pb, 'send')
    await logout()
    expect(send).not.toHaveBeenCalled()
    expect(device.unsubscribe).toHaveBeenCalled()
  })

  it('con la sesión ya rechazada solo desuscribe en el navegador', async () => {
    const device = pushDevice([])
    const send = vi.spyOn(pb, 'send')
    await logout()
    expect(send).not.toHaveBeenCalled()
    expect(device.unsubscribe).toHaveBeenCalled()
  })
})

describe('refreshSession', () => {
  it('sin sesión no llama al servidor', async () => {
    const spy = vi.spyOn(pb.collection('users'), 'authRefresh')
    await refreshSession()
    expect(spy).not.toHaveBeenCalled()
  })

  it('renueva la sesión si es válida', async () => {
    signIn()
    const spy = vi.spyOn(pb.collection('users'), 'authRefresh').mockResolvedValue({} as never)
    await refreshSession()
    expect(spy).toHaveBeenCalled()
  })

  it.each([401, 403, 404])('token rechazado (%i) → cierra sesión', async (status) => {
    signIn()
    vi.spyOn(pb.collection('users'), 'authRefresh').mockRejectedValue(apiError(status, 'x'))
    await refreshSession()
    expect(pb.authStore.isValid).toBe(false)
  })

  it('sin conexión mantiene la sesión', async () => {
    signIn()
    vi.spyOn(pb.collection('users'), 'authRefresh').mockRejectedValue(apiError(0, 'Failed to fetch'))
    await refreshSession()
    expect(pb.authStore.isValid).toBe(true)
  })
})
