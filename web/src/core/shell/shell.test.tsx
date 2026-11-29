import { fireEvent, screen, waitFor, within } from '@testing-library/react'
import { pb } from '../../lib/pb'
import { queryClient } from '../../lib/queryClient'
import { demoData } from '../../test/fixtures/modules'
import { apiError, hubCalls, mockActivity, mockHubSend, moduleItem, renderApp, signIn } from '../../test/utils'

vi.mock('../../modules/index', async () => {
  const { fixtureModules } = await import('../../test/fixtures/modules')
  return { modules: fixtureModules }
})

const casaA = { id: 'h1', collectionId: 'c', collectionName: 'households', name: 'Casa Pérez', icon: '🏡', timezone: 'Europe/Madrid', currency: 'EUR' }
const casaB = { ...casaA, id: 'h2', name: 'Abuelos', icon: '👵' }
const ana = { id: 'u1', email: 'ana@example.com', name: 'Ana' }

function mockCore({ role = 'member', households = [casaA, casaB] }: { role?: 'owner' | 'member'; households?: (typeof casaA)[] } = {}) {
  vi.spyOn(pb.collection('memberships'), 'getFullList').mockImplementation((async (opts?: { expand?: string; filter?: string }) =>
    opts?.expand === 'household'
      ? households.map((h, i) => ({ id: `mine${i}`, user: 'u1', household: h.id, role, expand: { household: h } }))
      : [{ id: 'm1', user: 'u1', household: 'h1', role, nickname: '', relation: '', color: '', expand: { user: ana } }]) as never)
  vi.spyOn(pb.collection('households'), 'getOne').mockImplementation((async (id: string) => {
    const h = households.find((x) => x.id === id)
    if (!h) throw apiError(404, "The requested resource wasn't found.")
    return h
  }) as never)
  mockActivity()
}

const nav = () => screen.getByRole('navigation', { name: 'Secciones de la casa' })

afterEach(() => {
  vi.restoreAllMocks()
  demoData.mockImplementation(async (householdId: string) => `Dato de ${householdId}`)
  pb.authStore.clear()
  queryClient.clear()
  localStorage.clear()
})

describe('navegación y panel según los módulos activos', () => {
  it('un módulo registrado aparece en navegación y panel solo en la casa que lo tiene activo', async () => {
    signIn(ana)
    mockCore()
    mockHubSend({ h1: [moduleItem('demo', true)], h2: [moduleItem('demo', false)] })
    renderApp('/h/h1')
    expect(await screen.findByText('Dato de h1')).toBeInTheDocument()
    expect(within(nav()).getByRole('link', { name: 'Demo' })).toHaveAttribute('href', '/h/h1/demo')
    expect(screen.getByRole('heading', { name: /Demo/ })).toBeInTheDocument()

    fireEvent.click(screen.getByRole('link', { name: 'Cambiar de casa' }))
    fireEvent.click(await screen.findByRole('link', { name: /Abuelos/ }))
    expect(await screen.findByRole('heading', { name: 'Panel' })).toBeInTheDocument()
    await waitFor(() => expect(screen.getByRole('banner')).toHaveTextContent('Abuelos'))
    expect(await screen.findByText(/Aún no hay módulos activos/)).toBeInTheDocument()
    expect(within(nav()).queryByRole('link', { name: 'Demo' })).not.toBeInTheDocument()
    expect(screen.queryByText(/Dato de/)).not.toBeInTheDocument()
  })

  it('cambiar de casa no muestra datos de la anterior mientras carga la nueva', async () => {
    signIn(ana)
    mockCore()
    mockHubSend({ h1: [moduleItem('demo', true)], h2: [moduleItem('demo', true)] })
    let releaseB: (v: string) => void = () => {}
    demoData.mockImplementation((h: string) => (h === 'h2' ? new Promise<string>((r) => (releaseB = r)) : Promise.resolve(`Dato de ${h}`)))
    const router = renderApp('/h/h1')
    expect(await screen.findByText('Dato de h1')).toBeInTheDocument()

    await router.navigate({ to: '/h/$householdId', params: { householdId: 'h2' } })
    await waitFor(() => expect(screen.getByRole('banner')).toHaveTextContent('Abuelos'))
    expect(await screen.findByText('Cargando demo…')).toBeInTheDocument()
    expect(screen.queryByText('Dato de h1')).not.toBeInTheDocument()
    releaseB('Dato de h2')
    expect(await screen.findByText('Dato de h2')).toBeInTheDocument()
  })

  it('todas las query keys de la casa llevan su householdId', async () => {
    signIn(ana)
    mockCore()
    mockHubSend({ h1: [moduleItem('demo', true)] })
    renderApp('/h/h1')
    await screen.findByText('Dato de h1')
    const keys = queryClient.getQueryCache().getAll().map((q) => q.queryKey)
    expect(keys.length).toBeGreaterThan(3)
    for (const key of keys) {
      expect(key[0] === 'me' ? key[1] : key.slice(0, 2)).toEqual(key[0] === 'me' ? 'u1' : ['household', 'h1'])
    }
    expect(keys).toContainEqual(['household', 'h1', 'demo', 'summary'])
  })

  it('ignora un módulo activo en el servidor que no tiene manifiesto en la web', async () => {
    signIn(ana)
    mockCore()
    mockHubSend({ h1: [moduleItem('fantasma', true)] })
    renderApp('/h/h1')
    expect(await screen.findByText(/Aún no hay módulos activos/)).toBeInTheDocument()
    expect(within(nav()).getAllByRole('link').map((l) => l.textContent)).toEqual(['🏠Panel', '⚙️La casa'])
  })

  it('la ruta de un módulo inactivo muestra un aviso y no la página', async () => {
    signIn(ana)
    mockCore()
    mockHubSend({ h1: [moduleItem('demo', false)] })
    renderApp('/h/h1/demo')
    expect(await screen.findByRole('heading', { name: 'Este módulo no está activo en esta casa' })).toBeInTheDocument()
    expect(screen.queryByText(/Página demo/)).not.toBeInTheDocument()
  })

  it('la ruta de un módulo activo monta su página con el householdId', async () => {
    signIn(ana)
    mockCore()
    mockHubSend({ h1: [moduleItem('demo', true)] })
    renderApp('/h/h1/demo')
    expect(await screen.findByRole('heading', { name: 'Página demo de h1' })).toBeInTheDocument()
    expect(within(nav()).getByRole('link', { name: 'Demo' })).toHaveAttribute('aria-current', 'page')
  })
})

describe('estados del panel', () => {
  it('carga: muestra un esqueleto mientras llegan los módulos', async () => {
    signIn(ana)
    mockCore()
    const send = vi.spyOn(pb, 'send').mockReturnValue(new Promise(() => {}))
    renderApp('/h/h1')
    expect(await screen.findByText('Cargando el panel…')).toBeInTheDocument()
    expect(send).toHaveBeenCalledWith('/api/hub/households/h1/modules', expect.objectContaining({ method: 'GET' }))
  })

  it('error esperado: aviso en línea con Reintentar', async () => {
    signIn(ana)
    mockCore()
    mockHubSend({ h1: apiError(0, 'Failed to fetch') })
    renderApp('/h/h1')
    expect(await screen.findByText(/No se puede conectar con el servidor/)).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Reintentar' })).toBeInTheDocument()
  })

  it('vacío para el owner: botón hacia los ajustes de módulos', async () => {
    signIn(ana)
    mockCore({ role: 'owner' })
    mockHubSend({ h1: [] })
    renderApp('/h/h1')
    const link = await screen.findByRole('link', { name: 'Activar módulos' })
    expect(link).toHaveAttribute('href', '/h/h1/casa')
  })

  it('vacío para un miembro: solo texto informativo', async () => {
    signIn(ana)
    mockCore()
    mockHubSend({ h1: [] })
    renderApp('/h/h1')
    expect(await screen.findByText(/Cuando quien gestiona la casa active módulos/)).toBeInTheDocument()
    expect(screen.queryByRole('link', { name: 'Activar módulos' })).not.toBeInTheDocument()
  })

  it('un widget que falla no tumba el panel', async () => {
    vi.spyOn(console, 'error').mockImplementation(() => {})
    signIn(ana)
    mockCore()
    mockHubSend({ h1: [moduleItem('demo', true), moduleItem('broken', true)] })
    renderApp('/h/h1')
    expect(await screen.findByText('Dato de h1')).toBeInTheDocument()
    expect(screen.getByText('No se ha podido mostrar «Roto».')).toBeInTheDocument()
    expect(screen.getByRole('heading', { name: 'Actividad' })).toBeInTheDocument()
    expect(screen.getByRole('heading', { name: 'Panel' })).toBeInTheDocument()
  })
})

describe('expulsión y casa ajena', () => {
  it('un 403 de la casa borra sus datos de la caché y vuelve al selector con un aviso neutro', async () => {
    signIn(ana)
    mockCore()
    const send = mockHubSend({ h1: [moduleItem('demo', true)] })
    const router = renderApp('/h/h1')
    expect(await screen.findByText('Dato de h1')).toBeInTheDocument()

    mockHubSend({ h1: apiError(403, 'No tienes acceso a esta casa') })
    await queryClient.invalidateQueries({ queryKey: ['household', 'h1', 'modules'] })
    await waitFor(() => expect(router.state.location.pathname).toBe('/'))
    expect(await screen.findByText('No tienes acceso a esa casa o ya no existe.')).toBeInTheDocument()
    await waitFor(() => expect(queryClient.getQueryCache().findAll({ queryKey: ['household', 'h1'] })).toHaveLength(0))
    expect(hubCalls(send)).toHaveLength(0)
  })

  it('un householdId inválido o ajeno lleva a la misma pantalla', async () => {
    signIn(ana)
    mockCore()
    mockHubSend({ hX: apiError(403, 'No tienes acceso a esta casa') })
    const router = renderApp('/h/hX')
    expect(await screen.findByText('No tienes acceso a esa casa o ya no existe.')).toBeInTheDocument()
    expect(router.state.location.pathname).toBe('/')
    expect(await screen.findByRole('heading', { name: 'Elige una casa' })).toBeInTheDocument()
  })
})

describe('menú de perfil en la cabecera de la casa', () => {
  const trigger = () => within(screen.getByRole('banner')).getByRole('button', { name: 'Menú de perfil' })

  it('«Cerrar sesión» está dentro del menú: el botón indica si está abierto y el foco entra en el menú', async () => {
    signIn(ana)
    mockCore()
    mockHubSend()
    renderApp('/h/h1')
    await waitFor(() => expect(screen.getByRole('banner')).toHaveTextContent('Casa Pérez'))
    expect(trigger()).toHaveAttribute('aria-expanded', 'false')
    expect(trigger()).toHaveAttribute('aria-haspopup', 'menu')
    expect(screen.queryByRole('button', { name: 'Cerrar sesión' })).not.toBeInTheDocument()
    expect(screen.queryByRole('menuitem', { name: 'Cerrar sesión' })).not.toBeInTheDocument()

    fireEvent.click(trigger())
    expect(trigger()).toHaveAttribute('aria-expanded', 'true')
    const menu = screen.getByRole('menu', { name: 'Menú de perfil' })
    expect(within(menu).getByText('Ana')).toBeInTheDocument()
    expect(within(menu).getByRole('menuitem', { name: 'Cerrar sesión' })).toHaveFocus()
  })

  it('Esc cierra el menú y devuelve el foco al botón', async () => {
    signIn(ana)
    mockCore()
    mockHubSend()
    renderApp('/h/h1')
    fireEvent.click(await screen.findByRole('button', { name: 'Menú de perfil' }))
    fireEvent.keyDown(screen.getByRole('menuitem', { name: 'Cerrar sesión' }), { key: 'Escape' })
    expect(screen.queryByRole('menu')).not.toBeInTheDocument()
    expect(trigger()).toHaveAttribute('aria-expanded', 'false')
    expect(trigger()).toHaveFocus()
  })

  it('pulsar fuera cierra el menú', async () => {
    signIn(ana)
    mockCore()
    mockHubSend()
    renderApp('/h/h1')
    fireEvent.click(await screen.findByRole('button', { name: 'Menú de perfil' }))
    expect(screen.getByRole('menu')).toBeInTheDocument()
    fireEvent.pointerDown(document.body)
    expect(screen.queryByRole('menu')).not.toBeInTheDocument()
  })

  it('«Cerrar sesión» desde el menú lleva al login', async () => {
    signIn(ana)
    mockCore()
    mockHubSend()
    renderApp('/h/h1')
    fireEvent.click(await screen.findByRole('button', { name: 'Menú de perfil' }))
    fireEvent.click(screen.getByRole('menuitem', { name: 'Cerrar sesión' }))
    expect(await screen.findByRole('heading', { name: 'Entrar' })).toBeInTheDocument()
    expect(pb.authStore.isValid).toBe(false)
  })
})
