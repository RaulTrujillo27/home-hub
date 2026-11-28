import { fireEvent, screen, waitFor, within } from '@testing-library/react'
import { pb } from '../../lib/pb'
import { queryClient } from '../../lib/queryClient'
import { apiError, hubCalls, mockActivity, mockHubSend, moduleItem, renderApp, signIn } from '../../test/utils'

vi.mock('../../modules/index', async () => {
  const { fixtureModules } = await import('../../test/fixtures/modules')
  return { modules: fixtureModules }
})

const casaA = { id: 'h1', collectionId: 'c', collectionName: 'households', name: 'Casa Pérez', icon: '🏡', timezone: 'Europe/Madrid', currency: 'EUR' }
const ana = { id: 'u1', email: 'ana@example.com', name: 'Ana' }

function mockCore(role: 'owner' | 'member' | null) {
  vi.spyOn(pb.collection('memberships'), 'getFullList').mockResolvedValue(
    role ? ([{ id: 'm1', user: 'u1', household: 'h1', role, nickname: '', relation: '', color: '', expand: { user: ana } }] as never) : [],
  )
  vi.spyOn(pb.collection('households'), 'getOne').mockResolvedValue(casaA as never)
  mockActivity()
}

const section = () => screen.getByRole('region', { name: 'Módulos' })

// Server catalog in dependency order; "fantasma" has no web manifest.
const catalog = (enabled: Record<string, boolean> = {}) => [
  moduleItem('shopping', !!enabled.shopping),
  moduleItem('meals', !!enabled.meals, ['shopping']),
  moduleItem('demo', !!enabled.demo),
  moduleItem('fantasma', !!enabled.fantasma),
]

afterEach(() => {
  vi.restoreAllMocks()
  pb.authStore.clear()
  queryClient.clear()
  localStorage.clear()
})

describe('ajustes de casa: módulos', () => {
  it('un miembro no ve la sección', async () => {
    signIn(ana)
    mockCore('member')
    mockHubSend({ h1: catalog() })
    renderApp('/h/h1/casa')
    expect(await screen.findByRole('heading', { name: 'La casa' })).toBeInTheDocument()
    await screen.findByText('Ana (tú)')
    expect(screen.queryByRole('region', { name: 'Módulos' })).not.toBeInTheDocument()
  })

  it('el owner ve el catálogo (nombre, icono, descripción y estado) sin módulos sin manifiesto', async () => {
    signIn(ana)
    mockCore('owner')
    mockHubSend({ h1: catalog({ demo: true }) })
    renderApp('/h/h1/casa')
    await waitFor(() => expect(within(section()).getAllByRole('listitem')).toHaveLength(3))
    const demo = within(section()).getByText('Demo').closest('li')!
    expect(demo).toHaveTextContent('🧪')
    expect(demo).toHaveTextContent('Módulo de ejemplo para tests.')
    expect(demo).toHaveTextContent('Activado')
    expect(within(demo).getByRole('button', { name: 'Desactivar Demo' })).toBeInTheDocument()
    expect(within(section()).queryByText('fantasma')).not.toBeInTheDocument()
  })

  it('el admin de plataforma sin membership también gestiona los módulos', async () => {
    signIn({ ...ana, platform_role: 'admin' })
    mockCore(null)
    mockHubSend({ h1: catalog() })
    renderApp('/h/h1/casa')
    expect(await within(await screen.findByRole('region', { name: 'Módulos' })).findByRole('button', { name: 'Activar Demo' })).toBeInTheDocument()
  })

  it('activar pide confirmación y avisa de las dependencias que también se activarán (D1)', async () => {
    signIn(ana)
    mockCore('owner')
    const send = mockHubSend({ h1: catalog() }, { items: catalog({ shopping: true, meals: true }) })
    renderApp('/h/h1/casa')
    fireEvent.click(await within(await screen.findByRole('region', { name: 'Módulos' })).findByRole('button', { name: 'Activar Menú' }))
    const dialog = screen.getByRole('dialog', { name: 'Activar Menú' })
    expect(dialog).toHaveTextContent('Para usar Menú también se activará: Lista de la compra.')
    fireEvent.click(within(dialog).getByRole('button', { name: 'Cancelar' }))
    expect(hubCalls(send)).toHaveLength(0)

    fireEvent.click(within(section()).getByRole('button', { name: 'Activar Menú' }))
    fireEvent.click(within(screen.getByRole('dialog')).getByRole('button', { name: 'Sí, activar' }))
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument())
    expect(send).toHaveBeenCalledWith('/api/hub/households/h1/modules/meals', { method: 'PUT', body: { enabled: true } })
    expect(within(section()).getByRole('button', { name: 'Desactivar Lista de la compra' })).toBeInTheDocument()
    expect(within(section()).getByRole('button', { name: 'Desactivar Menú' })).toBeInTheDocument()
    // The new module shows up in the navigation straight away.
    expect(within(screen.getByRole('navigation', { name: 'Secciones de la casa' })).getByRole('link', { name: 'Menú' })).toBeInTheDocument()
  })

  it('desactivar un módulo que usan otros está bloqueado y lo explica con sus nombres (D2)', async () => {
    signIn(ana)
    mockCore('owner')
    const send = mockHubSend({ h1: catalog({ shopping: true, meals: true }) })
    renderApp('/h/h1/casa')
    fireEvent.click(await within(await screen.findByRole('region', { name: 'Módulos' })).findByRole('button', { name: 'Desactivar Lista de la compra' }))
    const dialog = screen.getByRole('dialog', { name: 'No se puede desactivar Lista de la compra' })
    expect(dialog).toHaveTextContent('Lo usan estos módulos activos: Menú. Desactívalos antes.')
    expect(within(dialog).queryByRole('button', { name: /Sí, desactivar/ })).not.toBeInTheDocument()
    fireEvent.click(within(dialog).getByRole('button', { name: 'Entendido' }))
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
    expect(hubCalls(send)).toHaveLength(0)
  })

  it('desactivar avisa de que los datos no se borran y llama a PUT con enabled false', async () => {
    signIn(ana)
    mockCore('owner')
    const send = mockHubSend({ h1: catalog({ demo: true }) }, { items: catalog() })
    renderApp('/h/h1/casa')
    fireEvent.click(await within(await screen.findByRole('region', { name: 'Módulos' })).findByRole('button', { name: 'Desactivar Demo' }))
    const dialog = screen.getByRole('dialog', { name: 'Desactivar Demo' })
    expect(dialog).toHaveTextContent('Sus datos no se borran')
    fireEvent.click(within(dialog).getByRole('button', { name: 'Sí, desactivar' }))
    expect(await within(section()).findByRole('button', { name: 'Activar Demo' })).toBeInTheDocument()
    expect(send).toHaveBeenCalledWith('/api/hub/households/h1/modules/demo', { method: 'PUT', body: { enabled: false } })
    expect(within(section()).getByRole('status')).toHaveTextContent('Demo desactivado.')
  })

  it('muestra en línea el error del servidor', async () => {
    signIn(ana)
    mockCore('owner')
    mockHubSend({ h1: catalog({ shopping: true }) }, apiError(400, 'No se puede desactivar «shopping» porque lo usan estos módulos activos: meals. Desactívalos antes.'))
    renderApp('/h/h1/casa')
    fireEvent.click(await within(await screen.findByRole('region', { name: 'Módulos' })).findByRole('button', { name: 'Desactivar Lista de la compra' }))
    fireEvent.click(within(screen.getByRole('dialog')).getByRole('button', { name: 'Sí, desactivar' }))
    expect(await within(screen.getByRole('dialog')).findByRole('alert')).toHaveTextContent(/No se puede desactivar «shopping»/)
  })
})
