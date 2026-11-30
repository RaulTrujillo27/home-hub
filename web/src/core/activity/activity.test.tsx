import { fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { QueryClientProvider } from '@tanstack/react-query'
import { pb } from '../../lib/pb'
import { queryClient } from '../../lib/queryClient'
import { apiError, listResult, signIn } from '../../test/utils'
import { ActivityFeed } from './ActivityFeed'

vi.mock('../../modules/index', async () => {
  const { fixtureModules } = await import('../../test/fixtures/modules')
  return { modules: fixtureModules }
})

const luis = { id: 'u2', name: 'Luis' }

function event(id: string, created: string, extra: Record<string, unknown> = {}) {
  return {
    id,
    household: 'h1',
    actor: 'u2',
    module_id: '',
    action: 'member_added',
    ref_collection: 'users',
    ref_id: 'u3',
    summary: `Evento ${id}`,
    created,
    expand: { actor: luis },
    ...extra,
  }
}

function mockMembers() {
  vi.spyOn(pb.collection('memberships'), 'getFullList').mockResolvedValue([
    { id: 'm2', user: 'u2', household: 'h1', role: 'owner', nickname: 'Papá', relation: '', color: '#1E3A8A', expand: { user: luis } },
  ] as never)
}

function renderFeed(timezone = 'Europe/Madrid') {
  render(
    <QueryClientProvider client={queryClient}>
      <ActivityFeed householdId="h1" timezone={timezone} />
    </QueryClientProvider>,
  )
}

afterEach(() => {
  vi.restoreAllMocks()
  pb.authStore.clear()
  queryClient.clear()
})

describe('feed de actividad', () => {
  it('pide los eventos de la casa, más recientes primero, y pinta actor con apodo y avatar', async () => {
    signIn()
    mockMembers()
    const getList = vi.spyOn(pb.collection('activity'), 'getList').mockResolvedValue(
      listResult([event('e2', '2026-11-28 12:00:00.000Z'), event('e1', '2026-11-27 09:00:00.000Z')]) as never,
    )
    renderFeed()
    const items = await screen.findAllByRole('listitem')
    expect(items.map((li) => within(li).getByText(/Evento/).textContent)).toEqual(['Evento e2', 'Evento e1'])
    expect(within(items[0]!).getByText('Papá')).toBeInTheDocument()
    expect(within(items[0]!).getByText('P')).toHaveStyle({ backgroundColor: '#1E3A8A' })
    expect(getList).toHaveBeenCalledWith(1, 20, expect.objectContaining({ filter: 'household = "h1"', sort: '-created', expand: 'actor' }))
  })

  it('muestra las fechas en la zona horaria de la casa', async () => {
    signIn()
    mockMembers()
    vi.spyOn(pb.collection('activity'), 'getList').mockResolvedValue(listResult([event('e1', '2026-11-28 23:30:00.000Z')]) as never)
    renderFeed('America/New_York')
    const time = await screen.findByText(/18:30/)
    expect(time.tagName).toBe('TIME')
    expect(time).toHaveAttribute('datetime', '2026-11-28T23:30:00.000Z')
    expect(time.textContent).toMatch(/28/)
  })

  it('en otra zona horaria la misma fecha cambia de día', async () => {
    signIn()
    mockMembers()
    vi.spyOn(pb.collection('activity'), 'getList').mockResolvedValue(listResult([event('e1', '2026-11-28 23:30:00.000Z')]) as never)
    renderFeed('Europe/Madrid')
    const time = await screen.findByText(/0:30/)
    expect(time.textContent).toMatch(/29/)
  })

  it('pagina con "Ver más" y añade la página siguiente al final', async () => {
    signIn()
    mockMembers()
    const getList = vi
      .spyOn(pb.collection('activity'), 'getList')
      .mockResolvedValueOnce(listResult([event('e3', '2026-11-28 12:00:00.000Z')], 1, 2) as never)
      .mockResolvedValueOnce(listResult([event('e2', '2026-11-27 12:00:00.000Z')], 2, 2) as never)
    renderFeed()
    fireEvent.click(await screen.findByRole('button', { name: 'Ver más' }))
    expect(await screen.findByText('Evento e2')).toBeInTheDocument()
    expect(screen.getAllByRole('listitem').map((li) => within(li).getByText(/Evento/).textContent)).toEqual(['Evento e3', 'Evento e2'])
    expect(getList).toHaveBeenLastCalledWith(2, 20, expect.anything())
    expect(screen.queryByRole('button', { name: 'Ver más' })).not.toBeInTheDocument()
  })

  it('sin actor visible usa "Alguien" y nombra los módulos por su manifiesto', async () => {
    signIn()
    mockMembers()
    vi.spyOn(pb.collection('activity'), 'getList').mockResolvedValue(
      listResult([
        event('e1', '2026-11-28 12:00:00.000Z', {
          actor: 'u9',
          expand: undefined,
          action: 'module_enabled',
          ref_collection: 'modules',
          ref_id: 'meals',
          summary: 'Ha activado el módulo «meals»',
        }),
      ]) as never,
    )
    renderFeed()
    expect(await screen.findByText('Alguien')).toBeInTheDocument()
    expect(screen.getByText('Ha activado el módulo «Menú»')).toBeInTheDocument()
  })

  it('sin actor (admin de plataforma): la frase se lee entera, sin «Alguien»', async () => {
    signIn()
    mockMembers()
    vi.spyOn(pb.collection('activity'), 'getList').mockResolvedValue(
      listResult([
        event('e1', '2026-11-28 12:00:00.000Z', { actor: '', expand: undefined, summary: 'El administrador ha añadido a Nuevo a la casa' }),
      ]) as never,
    )
    renderFeed()
    expect(await screen.findByText('El administrador ha añadido a Nuevo a la casa')).toBeInTheDocument()
    expect(screen.queryByText('Alguien')).not.toBeInTheDocument()
  })

  it('vacío: explica que aún no hay actividad', async () => {
    signIn()
    mockMembers()
    vi.spyOn(pb.collection('activity'), 'getList').mockResolvedValue(listResult([]) as never)
    renderFeed()
    expect(await screen.findByRole('heading', { name: 'Aún no hay actividad' })).toBeInTheDocument()
  })

  it('error esperado: aviso en línea con Reintentar', async () => {
    signIn()
    mockMembers()
    const getList = vi.spyOn(pb.collection('activity'), 'getList').mockRejectedValue(apiError(0, 'Failed to fetch'))
    renderFeed()
    expect(await screen.findByText(/No se puede conectar/)).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'Reintentar' }))
    await waitFor(() => expect(getList.mock.calls.length).toBeGreaterThan(1))
  })
})
