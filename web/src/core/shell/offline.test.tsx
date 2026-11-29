import { act, fireEvent, screen } from '@testing-library/react'
import { onlineManager } from '@tanstack/react-query'
import { pb } from '../../lib/pb'
import { queryClient } from '../../lib/queryClient'
import { apiError, mockActivity, mockHubSend, moduleItem, renderApp, signIn } from '../../test/utils'

const casa = { id: 'h1', collectionId: 'c', collectionName: 'households', name: 'Casa Pérez', icon: '🏡', timezone: 'Europe/Madrid', currency: 'EUR' }
const ana = { id: 'u1', email: 'ana@example.com', name: 'Ana' }
const offline = () => apiError(0, 'Failed to fetch')

function setNavigatorOnline(value: boolean) {
  Object.defineProperty(navigator, 'onLine', { value, configurable: true })
  act(() => {
    window.dispatchEvent(new Event(value ? 'online' : 'offline'))
  })
}

afterEach(() => {
  delete (navigator as unknown as Record<string, unknown>).onLine
  onlineManager.setOnline(true)
  vi.restoreAllMocks()
  pb.authStore.clear()
  queryClient.clear()
  localStorage.clear()
})

describe('sin conexión', () => {
  it('sin red, la casa muestra «Sin conexión» con Reintentar en vez de cargar para siempre', async () => {
    signIn(ana)
    setNavigatorOnline(false)
    vi.spyOn(pb.collection('households'), 'getOne').mockRejectedValue(offline())
    vi.spyOn(pb.collection('memberships'), 'getFullList').mockRejectedValue(offline())
    mockHubSend({ h1: offline() })
    mockActivity(offline())
    renderApp('/h/h1')
    expect(await screen.findByText(/Sin conexión/, { selector: '[role=alert] *' }, { timeout: 4000 })).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Reintentar' })).toBeInTheDocument()
  })

  it('al volver la red, Reintentar carga los datos', async () => {
    signIn(ana)
    setNavigatorOnline(false)
    const getOne = vi.spyOn(pb.collection('households'), 'getOne').mockRejectedValue(offline())
    vi.spyOn(pb.collection('memberships'), 'getFullList').mockResolvedValue([] as never)
    mockHubSend({ h1: [moduleItem('board', false)] })
    mockActivity()
    renderApp('/h/h1')
    const retry = await screen.findByRole('button', { name: 'Reintentar' }, { timeout: 4000 })
    getOne.mockResolvedValue(casa as never)
    setNavigatorOnline(true)
    fireEvent.click(retry)
    expect(await screen.findByRole('heading', { name: 'Panel' })).toBeInTheDocument()
  })

  it('aviso global mientras el dispositivo está sin red', async () => {
    signIn(ana)
    vi.spyOn(pb.collection('households'), 'getOne').mockResolvedValue(casa as never)
    vi.spyOn(pb.collection('memberships'), 'getFullList').mockResolvedValue([] as never)
    mockHubSend({ h1: [] })
    mockActivity()
    renderApp('/h/h1')
    expect(await screen.findByRole('heading', { name: 'Panel' })).toBeInTheDocument()
    expect(screen.queryByText('Sin conexión', { exact: false, selector: '[role=status] *' })).not.toBeInTheDocument()
    setNavigatorOnline(false)
    expect(screen.getByRole('status', { name: 'Sin conexión' })).toBeInTheDocument()
    setNavigatorOnline(true)
    expect(screen.queryByRole('status', { name: 'Sin conexión' })).not.toBeInTheDocument()
  })
})
