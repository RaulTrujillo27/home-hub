import { fireEvent, screen, waitFor, within } from '@testing-library/react'
import { pb } from '../../lib/pb'
import { queryClient } from '../../lib/queryClient'
import { mockActivity, mockHubSend, moduleItem, renderApp, signIn } from '../../test/utils'

vi.mock('../../modules/index', async () => {
  const { demoModule } = await import('../../test/fixtures/modules')
  return {
    modules: Array.from({ length: 8 }, (_, i) => ({
      ...demoModule,
      id: `m${i + 1}`,
      name: `Mod ${i + 1}`,
      icon: '🧪',
      navOrder: i + 1,
      Widget: undefined,
    })),
  }
})

const casa = { id: 'h1', collectionId: 'c', collectionName: 'households', name: 'Casa Pérez', icon: '🏡', timezone: 'Europe/Madrid', currency: 'EUR' }
const ana = { id: 'u1', email: 'ana@example.com', name: 'Ana' }

function mockCore() {
  vi.spyOn(pb.collection('memberships'), 'getFullList').mockImplementation((async (opts?: { expand?: string }) =>
    opts?.expand === 'household'
      ? [{ id: 'mine0', user: 'u1', household: 'h1', role: 'member', expand: { household: casa } }]
      : [{ id: 'm1', user: 'u1', household: 'h1', role: 'member', nickname: '', relation: '', color: '', expand: { user: ana } }]) as never)
  vi.spyOn(pb.collection('households'), 'getOne').mockResolvedValue(casa as never)
  mockActivity()
}

const nav = () => screen.getByRole('navigation', { name: 'Secciones de la casa' })
const ids = (n: number) => Array.from({ length: n }, (_, i) => moduleItem(`m${i + 1}`, true))

async function open(n: number, path = '/h/h1') {
  signIn(ana)
  mockCore()
  mockHubSend({ h1: ids(n) })
  const router = renderApp(path)
  await within(await screen.findByRole('navigation', { name: 'Secciones de la casa' })).findByRole('link', { name: 'Panel' })
  await within(nav()).findByRole('link', { name: 'Mod 1' })
  return router
}

afterEach(() => {
  vi.restoreAllMocks()
  pb.authStore.clear()
  queryClient.clear()
  localStorage.clear()
})

describe('barra inferior con "Más"', () => {
  it.each([1, 3])('con %i módulos caben todos y no hay "Más"', async (n) => {
    await open(n)
    expect(within(nav()).queryByRole('button', { name: 'Más' })).not.toBeInTheDocument()
    expect(within(nav()).getAllByRole('link')).toHaveLength(n + 2)
    expect(within(nav()).getByRole('link', { name: 'La casa' })).toBeInTheDocument()
  })

  it('con 4 módulos hay 5 huecos: Panel, 3 módulos y "Más"', async () => {
    await open(4)
    const n = within(nav())
    expect(n.getAllByRole('link').map((l) => l.getAttribute('aria-label'))).toEqual(['Panel', 'Mod 1', 'Mod 2', 'Mod 3'])
    expect(n.getAllByRole('link').length + n.getAllByRole('button').length).toBe(5)
    expect(n.queryByRole('link', { name: 'La casa' })).not.toBeInTheDocument()
    const more = n.getByRole('button', { name: 'Más' })
    expect(more).toHaveAttribute('aria-haspopup', 'dialog')
    expect(more).toHaveAttribute('aria-expanded', 'false')

    fireEvent.click(more)
    expect(more).toHaveAttribute('aria-expanded', 'true')
    const dialog = screen.getByRole('dialog', { name: 'Más apps' })
    expect(within(dialog).getAllByRole('link').map((l) => l.getAttribute('aria-label'))).toEqual(['Mod 4', 'La casa'])
  })

  it('con 8 módulos el sheet lista el resto y "La casa"; elegir uno navega y cierra', async () => {
    const router = await open(8)
    const n = within(nav())
    expect(n.getAllByRole('link').length + n.getAllByRole('button').length).toBe(5)
    fireEvent.click(n.getByRole('button', { name: 'Más' }))
    const dialog = screen.getByRole('dialog', { name: 'Más apps' })
    expect(within(dialog).getAllByRole('link').map((l) => l.getAttribute('aria-label'))).toEqual(['Mod 4', 'Mod 5', 'Mod 6', 'Mod 7', 'Mod 8', 'La casa'])

    fireEvent.click(within(dialog).getByRole('link', { name: 'Mod 6' }))
    await waitFor(() => expect(router.state.location.pathname).toBe('/h/h1/m6'))
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
  })

  it('"La casa" desde el sheet navega y cierra', async () => {
    const router = await open(5)
    fireEvent.click(within(nav()).getByRole('button', { name: 'Más' }))
    fireEvent.click(within(screen.getByRole('dialog')).getByRole('link', { name: 'La casa' }))
    await waitFor(() => expect(router.state.location.pathname).toBe('/h/h1/casa'))
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
  })

  it('"Más" se marca activo en un módulo oculto y en La casa, no en uno visible', async () => {
    const router = await open(8, '/h/h1/m2')
    expect(within(nav()).getByRole('button', { name: 'Más' })).not.toHaveAttribute('aria-current')
    await router.navigate({ to: '/h/$householdId/$moduleId', params: { householdId: 'h1', moduleId: 'm7' } })
    await waitFor(() => expect(within(nav()).getByRole('button', { name: 'Más' })).toHaveAttribute('aria-current', 'page'))
    await router.navigate({ to: '/h/$householdId/casa', params: { householdId: 'h1' } })
    await waitFor(() => expect(within(nav()).getByRole('button', { name: 'Más' })).toHaveAttribute('aria-current', 'page'))
  })
})
