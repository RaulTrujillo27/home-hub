import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { QueryClientProvider } from '@tanstack/react-query'
import { registerNativePush, type PushPermission, type PushPlatform, type PushSupport } from '../../lib/native'
import { pb } from '../../lib/pb'
import { queryClient } from '../../lib/queryClient'
import { apiError, signIn } from '../../test/utils'
import { ErrorBoundary } from '../../ui/ErrorBoundary'
import { enablePush, resetPushResync, resyncPush } from './device'
import { NoticesSection } from './NoticesSection'
import { base64UrlToBytes, PushDeviceError, webPush } from './platform'

const SUB = { endpoint: 'https://fcm.googleapis.com/fcm/send/abc', keys: { p256dh: 'p256', auth: 'auth' } }
const KEY = 'BAECAwQ' // base64url of [4, 1, 2, 3, 4]
const PREFS = [
  { type: 'calendar.event_created', module: 'calendar', label: 'Eventos nuevos', enabled: true },
  { type: 'calendar.reminder', module: 'calendar', label: 'Recordatorios de eventos', enabled: true },
  { type: 'chores.today', module: 'chores', label: 'Tareas de hoy', enabled: true },
  { type: 'shopping.items_added', module: 'shopping', label: 'Cambios en la lista de la compra', enabled: false },
]

type FakeOptions = { support?: PushSupport; permission?: PushPermission; answer?: PushPermission; subscribed?: boolean }

/** A push transport under test control (the same hook the native app uses in E9). */
function fakePlatform({ support = 'supported', permission = 'default', answer = 'granted', subscribed = false }: FakeOptions = {}) {
  const state = { permission, subscribed }
  const platform = {
    support: () => support,
    permission: () => state.permission,
    requestPermission: vi.fn(async () => {
      state.permission = answer
      return answer
    }),
    current: vi.fn(async () => (state.subscribed ? SUB : null)),
    subscribe: vi.fn(async () => {
      state.subscribed = true
      return SUB
    }),
    unsubscribe: vi.fn(async () => {
      state.subscribed = false
    }),
  } satisfies PushPlatform
  registerNativePush(platform)
  return platform
}

type Handler = (body: unknown) => unknown
/** pb.send by "METHOD path"; a handler returning an Error rejects with it. */
function mockPush(routes: Record<string, Handler | unknown>) {
  return vi.spyOn(pb, 'send').mockImplementation((async (path: string, options?: { method?: string; body?: unknown }) => {
    const key = `${options?.method ?? 'GET'} ${path}`
    if (!(key in routes)) throw new Error(`unexpected ${key}`)
    const route = routes[key]
    const result = typeof route === 'function' ? (route as Handler)(options?.body) : route
    if (result instanceof Error) throw result
    return structuredClone(result)
  }) as never)
}

const enabledServer = (extra: Record<string, Handler | unknown> = {}) =>
  mockPush({
    'GET /api/hub/push/config': { enabled: true, publicKey: KEY },
    'GET /api/hub/push/preferences': { types: PREFS },
    'POST /api/hub/push/subscriptions': undefined,
    'DELETE /api/hub/push/subscriptions': undefined,
    ...extra,
  })

function renderSection() {
  return render(
    <QueryClientProvider client={queryClient}>
      <ErrorBoundary>
        <NoticesSection />
      </ErrorBoundary>
    </QueryClientProvider>,
  )
}

beforeEach(() => signIn())

afterEach(() => {
  cleanup()
  registerNativePush(null)
  resetPushResync()
  queryClient.clear()
  vi.restoreAllMocks()
  vi.unstubAllGlobals()
  pb.authStore.clear()
})

describe('sección «Avisos»: según el dispositivo', () => {
  it('navegador sin avisos: lo explica y no llama al servidor', () => {
    const send = vi.spyOn(pb, 'send')
    renderSection()
    expect(screen.getByRole('heading', { name: 'Avisos' })).toBeInTheDocument()
    expect(screen.getByText(/Este navegador no admite avisos/)).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Activar en este dispositivo' })).not.toBeInTheDocument()
    expect(send).not.toHaveBeenCalled()
  })

  it('iPhone sin la app instalada: guía de instalación y no se ofrece activar', () => {
    const platform = fakePlatform({ support: 'ios-install' })
    const send = vi.spyOn(pb, 'send')
    renderSection()
    expect(screen.getByText(/solo llegan a la app instalada/)).toBeInTheDocument()
    expect(screen.getByText('Añadir a pantalla de inicio')).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Activar en este dispositivo' })).not.toBeInTheDocument()
    expect(platform.requestPermission).not.toHaveBeenCalled()
    expect(send).not.toHaveBeenCalled()
  })

  it('servidor sin avisos (sin VAPID): lo explica sin ofrecer activar', async () => {
    fakePlatform()
    mockPush({ 'GET /api/hub/push/config': { enabled: false, publicKey: '' } })
    renderSection()
    expect(await screen.findByText(/no están configurados en este servidor/)).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Activar en este dispositivo' })).not.toBeInTheDocument()
  })

  it('carga y error en línea con «Reintentar»', async () => {
    fakePlatform()
    const send = mockPush({ 'GET /api/hub/push/config': apiError(0, 'Failed to fetch') })
    renderSection()
    expect(screen.getByRole('status')).toHaveTextContent('Cargando los avisos…')
    // The query client retries once before showing the error.
    expect(await screen.findByText(/Sin conexión/, undefined, { timeout: 3000 })).toBeInTheDocument()
    send.mockResolvedValue({ enabled: false, publicKey: '' } as never)
    fireEvent.click(screen.getByRole('button', { name: 'Reintentar' }))
    expect(await screen.findByText(/no están configurados en este servidor/)).toBeInTheDocument()
  })

  it('bloqueados en el navegador: explica cómo desbloquearlos, sin error', async () => {
    fakePlatform({ permission: 'denied' })
    enabledServer()
    renderSection()
    expect(await screen.findByText('Los avisos están bloqueados en este dispositivo.')).toBeInTheDocument()
    expect(screen.getByText(/toca el candado/)).toBeInTheDocument()
    expect(screen.queryByRole('alert')).not.toBeInTheDocument()
  })
})

describe('sección «Avisos»: activar en este dispositivo', () => {
  it('el permiso solo se pide al pulsar; luego suscribe y lo guarda en el servidor', async () => {
    const platform = fakePlatform()
    const send = enabledServer()
    renderSection()
    const activate = await screen.findByRole('button', { name: 'Activar en este dispositivo' })
    expect(platform.requestPermission).not.toHaveBeenCalled()
    expect(platform.subscribe).not.toHaveBeenCalled()

    fireEvent.click(activate)

    expect(platform.requestPermission).toHaveBeenCalledTimes(1)
    expect(await screen.findByText('Activados en este dispositivo.')).toBeInTheDocument()
    expect(platform.subscribe).toHaveBeenCalledWith(KEY)
    expect(send).toHaveBeenCalledWith('/api/hub/push/subscriptions', { method: 'POST', body: SUB, requestKey: null })
    expect(screen.getByRole('button', { name: 'Enviar aviso de prueba' })).toBeInTheDocument()
  })

  it('si se deniega, muestra cómo desbloquearlo, sin error ni suscripción', async () => {
    const platform = fakePlatform({ answer: 'denied' })
    enabledServer()
    renderSection()
    fireEvent.click(await screen.findByRole('button', { name: 'Activar en este dispositivo' }))
    expect(await screen.findByText('Los avisos están bloqueados en este dispositivo.')).toBeInTheDocument()
    expect(platform.subscribe).not.toHaveBeenCalled()
    expect(screen.queryByRole('alert')).not.toBeInTheDocument()
  })

  it('si se cierra el diálogo sin elegir, sigue sin activar y lo dice', async () => {
    fakePlatform({ answer: 'default' })
    enabledServer()
    renderSection()
    fireEvent.click(await screen.findByRole('button', { name: 'Activar en este dispositivo' }))
    expect(await screen.findByText(/No has dado permiso/)).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Activar en este dispositivo' })).toBeEnabled()
  })

  it('si el servidor la rechaza: error en línea y se deshace la suscripción del navegador', async () => {
    const platform = fakePlatform()
    enabledServer({ 'POST /api/hub/push/subscriptions': apiError(400, 'Ese servicio de avisos no está permitido.') })
    renderSection()
    fireEvent.click(await screen.findByRole('button', { name: 'Activar en este dispositivo' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('Ese servicio de avisos no está permitido.')
    expect(platform.unsubscribe).toHaveBeenCalled()
    expect(screen.getByRole('button', { name: 'Activar en este dispositivo' })).toBeInTheDocument()
  })

  it('si falla el navegador: error en línea, no la pantalla de error', async () => {
    const platform = fakePlatform()
    platform.subscribe.mockRejectedValue(new PushDeviceError('push: subscribe failed'))
    enabledServer()
    renderSection()
    fireEvent.click(await screen.findByRole('button', { name: 'Activar en este dispositivo' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('No se han podido cambiar los avisos en este dispositivo.')
  })

  it('un error inesperado del servidor va al ErrorBoundary', async () => {
    fakePlatform()
    enabledServer({ 'POST /api/hub/push/subscriptions': apiError(500, 'boom') })
    vi.spyOn(console, 'error').mockImplementation(() => {})
    renderSection()
    fireEvent.click(await screen.findByRole('button', { name: 'Activar en este dispositivo' }))
    expect(await screen.findByRole('heading', { name: 'Algo ha fallado' })).toBeInTheDocument()
  })
})

describe('sección «Avisos»: activados', () => {
  it('aviso de prueba: enviado o, si hubo otro hace poco, el mensaje del servidor', async () => {
    fakePlatform({ permission: 'granted', subscribed: true })
    let calls = 0
    enabledServer({
      'POST /api/hub/push/test': () => (++calls === 1 ? { sent: 1 } : apiError(429, 'Espera un minuto antes de enviar otro aviso de prueba.')),
    })
    renderSection()
    fireEvent.click(await screen.findByRole('button', { name: 'Enviar aviso de prueba' }))
    expect(await screen.findByText(/Aviso de prueba enviado/)).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'Enviar aviso de prueba' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('Espera un minuto')
  })

  it('desactivar: el servidor lo olvida y el navegador se desuscribe', async () => {
    const platform = fakePlatform({ permission: 'granted', subscribed: true })
    const send = enabledServer()
    renderSection()
    fireEvent.click(await screen.findByRole('button', { name: 'Desactivar en este dispositivo' }))
    expect(await screen.findByText('Avisos desactivados en este dispositivo.')).toBeInTheDocument()
    expect(send).toHaveBeenCalledWith('/api/hub/push/subscriptions', { method: 'DELETE', body: { endpoint: SUB.endpoint }, requestKey: null })
    expect(platform.unsubscribe).toHaveBeenCalled()
    expect(screen.getByRole('button', { name: 'Activar en este dispositivo' })).toBeInTheDocument()
  })
})

describe('sección «Avisos»: tipos de aviso', () => {
  it('un interruptor con etiqueta por tipo, agrupados por módulo; cambiar uno lo guarda', async () => {
    fakePlatform({ permission: 'granted', subscribed: true })
    const send = enabledServer({
      'PUT /api/hub/push/preferences': (body: unknown) => ({
        types: PREFS.map((p) => ({ ...p, enabled: p.type in (body as object) ? (body as Record<string, boolean>)[p.type] : p.enabled })),
      }),
    })
    renderSection()
    const shopping = await screen.findByRole('switch', { name: 'Cambios en la lista de la compra' })
    expect(shopping).not.toBeChecked()
    expect(screen.getByRole('switch', { name: 'Tareas de hoy' })).toBeChecked()
    expect(screen.getAllByRole('switch')).toHaveLength(4)
    expect(screen.getByRole('heading', { name: 'Calendario' })).toBeInTheDocument()

    fireEvent.click(shopping)

    await waitFor(() => expect(screen.getByRole('switch', { name: 'Cambios en la lista de la compra' })).toBeChecked())
    expect(send).toHaveBeenCalledWith('/api/hub/push/preferences', { method: 'PUT', body: { 'shopping.items_added': true }, requestKey: null })
  })

  it('error esperado al guardar: en línea y el interruptor no cambia', async () => {
    fakePlatform({ permission: 'granted', subscribed: true })
    enabledServer({ 'PUT /api/hub/push/preferences': apiError(0, 'Failed to fetch') })
    renderSection()
    fireEvent.click(await screen.findByRole('switch', { name: 'Tareas de hoy' }))
    const group = screen.getByRole('group', { name: 'Qué avisos quieres recibir' })
    expect(await within(group).findByRole('alert')).toHaveTextContent(/Sin conexión/)
    expect(screen.getByRole('switch', { name: 'Tareas de hoy' })).toBeChecked()
  })

  it('sin módulos con avisos en ninguna casa: estado vacío', async () => {
    fakePlatform()
    enabledServer({ 'GET /api/hub/push/preferences': { types: [] } })
    renderSection()
    expect(await screen.findByText(/Aún no hay avisos que elegir/)).toBeInTheDocument()
    expect(screen.queryByRole('switch')).not.toBeInTheDocument()
  })
})

describe('enablePush', () => {
  it('no suscribe sin permiso', async () => {
    const platform = fakePlatform()
    await expect(enablePush(Promise.resolve('denied'), KEY)).resolves.toBe('denied')
    await expect(enablePush(Promise.resolve('default'), KEY)).resolves.toBe('off')
    expect(platform.subscribe).not.toHaveBeenCalled()
  })
})

describe('reenvío al abrir la app', () => {
  it('con permiso y suscripción, la vuelve a guardar una sola vez por usuario', async () => {
    fakePlatform({ permission: 'granted', subscribed: true })
    const send = enabledServer()
    await resyncPush('u1')
    await resyncPush('u1')
    const posts = send.mock.calls.filter(([path, o]) => path === '/api/hub/push/subscriptions' && (o as { method: string }).method === 'POST')
    expect(posts).toHaveLength(1)
  })

  it('sin permiso, sin suscripción o con el servidor sin avisos no guarda nada', async () => {
    for (const [opts, enabled] of [[{ permission: 'default' as const, subscribed: true }, true], [{ permission: 'granted' as const }, true], [{ permission: 'granted' as const, subscribed: true }, false]] as const) {
      resetPushResync()
      fakePlatform(opts)
      const send = mockPush({ 'GET /api/hub/push/config': { enabled, publicKey: KEY }, 'POST /api/hub/push/subscriptions': undefined })
      await resyncPush('u1')
      expect(send.mock.calls.some(([path]) => path === '/api/hub/push/subscriptions')).toBe(false)
      send.mockRestore()
    }
  })

  it('un fallo esperado (sin conexión) se reintenta en la siguiente apertura, sin romper nada', async () => {
    fakePlatform({ permission: 'granted', subscribed: true })
    const send = enabledServer({ 'POST /api/hub/push/subscriptions': apiError(0, 'Failed to fetch') })
    await expect(resyncPush('u1')).resolves.toBeUndefined()
    await resyncPush('u1')
    expect(send.mock.calls.filter(([path]) => path === '/api/hub/push/subscriptions')).toHaveLength(2)
  })
})

describe('webPush (navegador)', () => {
  function stubBrowser({ push = true, ua = 'Mozilla/5.0 (Linux; Android 14) Chrome/130', standalone = false } = {}) {
    vi.stubGlobal('navigator', { ...navigator, userAgent: ua, maxTouchPoints: 5, standalone, serviceWorker: {} })
    if (push) {
      vi.stubGlobal('PushManager', class {})
      vi.stubGlobal('Notification', { permission: 'default' })
    }
  }

  it('detecta soporte, iPhone sin instalar y navegadores sin avisos', () => {
    stubBrowser()
    expect(webPush.support()).toBe('supported')
    vi.unstubAllGlobals()
    stubBrowser({ push: false, ua: 'Mozilla/5.0 (iPhone; CPU iPhone OS 17_0 like Mac OS X) Safari/604.1' })
    expect(webPush.support()).toBe('ios-install')
    vi.unstubAllGlobals()
    stubBrowser({ push: false, ua: 'Mozilla/5.0 (iPhone; CPU iPhone OS 15_0 like Mac OS X)', standalone: true })
    expect(webPush.support()).toBe('unsupported')
  })

  it('suscribe con la clave del servidor y rehace la suscripción hecha con otra clave', async () => {
    const old = { options: { applicationServerKey: new Uint8Array([9, 9]).buffer }, unsubscribe: vi.fn(async () => true) }
    const fresh = { toJSON: () => ({ endpoint: SUB.endpoint, keys: SUB.keys }) }
    const pushManager = { getSubscription: vi.fn(async () => old), subscribe: vi.fn(async () => fresh) }
    vi.stubGlobal('navigator', { ...navigator, serviceWorker: { ready: Promise.resolve({ pushManager }) } })
    await expect(webPush.subscribe(KEY)).resolves.toEqual(SUB)
    expect(old.unsubscribe).toHaveBeenCalled()
    expect(pushManager.subscribe).toHaveBeenCalledWith({ userVisibleOnly: true, applicationServerKey: base64UrlToBytes(KEY) })
  })

  it('los fallos del navegador llegan como PushDeviceError', async () => {
    const pushManager = { getSubscription: vi.fn(async () => null), subscribe: vi.fn(async () => { throw new DOMException('x', 'AbortError') }) }
    vi.stubGlobal('navigator', { ...navigator, serviceWorker: { ready: Promise.resolve({ pushManager }) } })
    await expect(webPush.subscribe(KEY)).rejects.toBeInstanceOf(PushDeviceError)
  })

  it('base64url → bytes', () => {
    expect([...base64UrlToBytes(KEY)]).toEqual([4, 1, 2, 3, 4])
    expect([...base64UrlToBytes('-_8')]).toEqual([251, 255])
  })
})
