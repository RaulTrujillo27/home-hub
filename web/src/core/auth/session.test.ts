import { pb } from '../../lib/pb'
import { queryClient } from '../../lib/queryClient'
import { apiError, signIn } from '../../test/utils'
import { forgetHashSecret, logout, refreshSession, safeRedirect, takeHashSecret } from './session'

afterEach(() => {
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
