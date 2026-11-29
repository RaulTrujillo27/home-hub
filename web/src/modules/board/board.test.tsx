import { fireEvent, screen, waitFor, within } from '@testing-library/react'
import { pb } from '../../lib/pb'
import { queryClient } from '../../lib/queryClient'
import { apiError, mockActivity, mockHubSend, moduleItem, renderApp, signIn } from '../../test/utils'

const casaA = { id: 'h1', collectionId: 'c', collectionName: 'households', name: 'Casa Pérez', icon: '🏡', timezone: 'Europe/Madrid', currency: 'EUR' }
const ana = { id: 'u1', email: 'ana@example.com', name: 'Ana' }
const luis = { id: 'u2', name: 'Luis' }

function note(id: string, author: { id: string; name: string }, extra: Record<string, unknown> = {}) {
  return {
    id,
    collectionName: 'board_notes',
    household: 'h1',
    author: author.id,
    text: `Nota ${id}`,
    color: 'yellow',
    pinned: false,
    created: '2026-11-28 10:00:00.000Z',
    updated: '2026-11-28 10:00:00.000Z',
    expand: { author },
    ...extra,
  }
}

const notesApi = () => pb.collection('board_notes')

function mockHousehold(role: 'owner' | 'member' = 'member', notes: unknown[] | Error = []) {
  vi.spyOn(pb.collection('memberships'), 'getFullList').mockResolvedValue([
    { id: 'm1', user: 'u1', household: 'h1', role, nickname: 'Anita', relation: '', color: '#2563EB', expand: { user: ana } },
    { id: 'm2', user: 'u2', household: 'h1', role: 'member', nickname: '', relation: '', color: '#FDE68A', expand: { user: luis } },
  ] as never)
  vi.spyOn(pb.collection('households'), 'getOne').mockResolvedValue(casaA as never)
  mockActivity()
  mockHubSend({ h1: [moduleItem('board', true)] })
  const list = vi.spyOn(notesApi(), 'getFullList').mockImplementation((async () => {
    if (notes instanceof Error) throw notes
    return structuredClone(notes)
  }) as never)
  return list
}

const card = (text: string) => screen.getByText(text).closest('li')!

function typeText(value: string) {
  fireEvent.change(screen.getByLabelText('Texto de la nota'), { target: { value } })
}

afterEach(() => {
  vi.restoreAllMocks()
  pb.authStore.clear()
  queryClient.clear()
  localStorage.clear()
})

describe('pantalla del tablón', () => {
  it('lista las notas de la casa con las fijadas primero, autor con apodo y fecha', async () => {
    signIn(ana)
    const list = mockHousehold('member', [note('n2', ana, { pinned: true, text: 'Hay pan' }), note('n1', luis, { text: 'Viene el fontanero' })])
    renderApp('/h/h1/board')
    expect(await screen.findByRole('heading', { name: 'Tablón' })).toBeInTheDocument()
    const items = await screen.findAllByRole('listitem')
    expect(items[0]).toHaveTextContent('Hay pan')
    expect(items[0]).toHaveTextContent('Fijada')
    expect(items[0]).toHaveTextContent('Anita')
    expect(items[1]).toHaveTextContent('Viene el fontanero')
    expect(items[1]).toHaveTextContent('Luis')
    expect(within(items[1]!).getByText(/11:00/).tagName).toBe('TIME')
    expect(list).toHaveBeenCalledWith(expect.objectContaining({ filter: 'household = "h1"', sort: '-pinned,-created', expand: 'author' }))
  })

  it('vacío: invita a escribir la primera nota', async () => {
    signIn(ana)
    mockHousehold()
    renderApp('/h/h1/board')
    expect(await screen.findByRole('heading', { name: 'Aún no hay notas' })).toBeInTheDocument()
  })

  it('error esperado: aviso en línea con Reintentar', async () => {
    signIn(ana)
    mockHousehold('member', apiError(0, 'Failed to fetch'))
    renderApp('/h/h1/board')
    expect(await screen.findByText(/No se puede conectar/)).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Reintentar' })).toBeInTheDocument()
  })

  it('carga: esqueleto mientras llegan las notas', async () => {
    signIn(ana)
    mockHousehold()
    vi.spyOn(notesApi(), 'getFullList').mockReturnValue(new Promise(() => {}))
    renderApp('/h/h1/board')
    expect(await screen.findByText('Cargando notas…')).toBeInTheDocument()
  })

  it('si fallan las notas mientras cargan los miembros, solo se ve el error', async () => {
    signIn(ana)
    mockHousehold('member', apiError(0, 'Failed to fetch'))
    vi.spyOn(pb.collection('memberships'), 'getFullList').mockReturnValue(new Promise(() => {}))
    renderApp('/h/h1/board')
    expect(await screen.findByText(/No se puede conectar/)).toBeInTheDocument()
    expect(screen.queryByText('Cargando notas…')).not.toBeInTheDocument()
  })

  it('crea una nota como autor, con color, y valida el texto vacío', async () => {
    signIn(ana)
    mockHousehold()
    const create = vi.spyOn(notesApi(), 'create').mockResolvedValue(note('n9', ana) as never)
    renderApp('/h/h1/board')
    fireEvent.click(await screen.findByRole('button', { name: 'Nueva nota' }))
    const dialog = screen.getByRole('dialog', { name: 'Nueva nota' })
    typeText('   ')
    fireEvent.click(within(dialog).getByRole('button', { name: 'Publicar' }))
    expect(within(dialog).getByRole('alert')).toHaveTextContent('Escribe algo en la nota.')
    expect(create).not.toHaveBeenCalled()

    typeText('  Hay pan en el congelador ')
    fireEvent.click(within(dialog).getByRole('radio', { name: 'Verde' }))
    fireEvent.click(within(dialog).getByRole('button', { name: 'Publicar' }))
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument())
    expect(create).toHaveBeenCalledWith({ household: 'h1', author: 'u1', text: 'Hay pan en el congelador', color: 'green' })
  })

  it('muestra en línea el error del servidor al crear', async () => {
    signIn(ana)
    mockHousehold()
    vi.spyOn(notesApi(), 'create').mockRejectedValue(apiError(400, 'Failed to create record.', { text: { code: 'validation_length_out_of_range', message: 'x' } }))
    renderApp('/h/h1/board')
    fireEvent.click(await screen.findByRole('button', { name: 'Nueva nota' }))
    typeText('Hola')
    fireEvent.click(screen.getByRole('button', { name: 'Publicar' }))
    expect(await within(screen.getByRole('dialog')).findByRole('alert')).toHaveTextContent('El texto es obligatorio y admite hasta 500 caracteres.')
  })

  it('solo el autor ve Editar; editar envía solo texto y color', async () => {
    signIn(ana)
    mockHousehold('member', [note('n1', ana, { text: 'Mía' }), note('n2', luis, { text: 'De Luis' })])
    const update = vi.spyOn(notesApi(), 'update').mockResolvedValue(note('n1', ana) as never)
    renderApp('/h/h1/board')
    await screen.findByText('Mía')
    expect(within(card('De Luis')).queryByRole('button', { name: 'Editar' })).not.toBeInTheDocument()
    fireEvent.click(within(card('Mía')).getByRole('button', { name: 'Editar' }))
    const dialog = screen.getByRole('dialog', { name: 'Editar nota' })
    expect(screen.getByLabelText('Texto de la nota')).toHaveValue('Mía')
    typeText('Mía, editada')
    fireEvent.click(within(dialog).getByRole('radio', { name: 'Rosa' }))
    fireEvent.click(within(dialog).getByRole('button', { name: 'Guardar cambios' }))
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument())
    expect(update).toHaveBeenCalledWith('n1', { text: 'Mía, editada', color: 'pink' })
  })

  it('fijar una nota ajena envía solo {pinned}', async () => {
    signIn(ana)
    const notes = [note('n2', luis, { text: 'De Luis' })]
    mockHousehold('member', notes)
    // Like the server: the update is what the next list returns.
    const update = vi.spyOn(notesApi(), 'update').mockImplementation((async (id: string, body: { pinned: boolean }) => {
      Object.assign(notes[0]!, body)
      return note(id, luis, { text: 'De Luis', ...body })
    }) as never)
    renderApp('/h/h1/board')
    await screen.findByText('De Luis')
    fireEvent.click(within(card('De Luis')).getByRole('button', { name: 'Fijar' }))
    // Wait for the UI to settle on the pinned note instead of a fixed timeout.
    expect(await within(card('De Luis')).findByRole('button', { name: 'Desfijar' })).toBeEnabled()
    expect(update).toHaveBeenCalledTimes(1)
    expect(update).toHaveBeenCalledWith('n2', { pinned: true })
  })

  it('desfijar envía {pinned: false} y un 404 se muestra en la nota', async () => {
    signIn(ana)
    mockHousehold('member', [note('n2', luis, { text: 'De Luis', pinned: true })])
    const update = vi.spyOn(notesApi(), 'update').mockRejectedValue(apiError(404, "The requested resource wasn't found."))
    renderApp('/h/h1/board')
    await screen.findByText('De Luis')
    fireEvent.click(within(card('De Luis')).getByRole('button', { name: 'Desfijar' }))
    expect(await within(card('De Luis')).findByRole('alert')).toHaveTextContent('Esta nota ya no existe o no tienes permiso para cambiarla.')
    expect(update).toHaveBeenCalledWith('n2', { pinned: false })
  })

  it('borrar pide confirmación: cancelar no borra, confirmar llama a delete', async () => {
    signIn(ana)
    mockHousehold('member', [note('n1', ana, { text: 'Mía' })])
    const remove = vi.spyOn(notesApi(), 'delete').mockResolvedValue(true)
    renderApp('/h/h1/board')
    await screen.findByText('Mía')
    fireEvent.click(within(card('Mía')).getByRole('button', { name: 'Borrar' }))
    const dialog = screen.getByRole('dialog', { name: '¿Borrar esta nota?' })
    fireEvent.click(within(dialog).getByRole('button', { name: 'Cancelar' }))
    expect(remove).not.toHaveBeenCalled()
    fireEvent.click(within(card('Mía')).getByRole('button', { name: 'Borrar' }))
    fireEvent.click(within(screen.getByRole('dialog')).getByRole('button', { name: 'Sí, borrar' }))
    await waitFor(() => expect(remove).toHaveBeenCalledWith('n1'))
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument())
  })

  it('un miembro no puede borrar notas ajenas; el owner sí', async () => {
    signIn(ana)
    mockHousehold('member', [note('n2', luis, { text: 'De Luis' })])
    renderApp('/h/h1/board')
    await screen.findByText('De Luis')
    expect(within(card('De Luis')).queryByRole('button', { name: 'Borrar' })).not.toBeInTheDocument()
  })

  it('el owner ve Borrar en notas ajenas pero no Editar', async () => {
    signIn(ana)
    mockHousehold('owner', [note('n2', luis, { text: 'De Luis' })])
    renderApp('/h/h1/board')
    await screen.findByText('De Luis')
    expect(within(card('De Luis')).getByRole('button', { name: 'Borrar' })).toBeInTheDocument()
    expect(within(card('De Luis')).queryByRole('button', { name: 'Editar' })).not.toBeInTheDocument()
  })
})

describe('widget del tablón en el panel', () => {
  const widget = () => screen.getByRole('region', { name: /Tablón/ })

  it('muestra las fijadas y las 3 más recientes', async () => {
    signIn(ana)
    mockHousehold('member', [
      note('p1', ana, { pinned: true, text: 'Fijada 1' }),
      note('p2', luis, { pinned: true, text: 'Fijada 2' }),
      note('r1', ana, { text: 'Reciente 1' }),
      note('r2', ana, { text: 'Reciente 2' }),
      note('r3', luis, { text: 'Reciente 3' }),
      note('r4', luis, { text: 'Antigua' }),
    ])
    renderApp('/h/h1')
    expect(await screen.findByText('Fijada 1')).toBeInTheDocument()
    expect(within(widget()).getAllByRole('listitem').map((li) => li.textContent)).toEqual([
      expect.stringContaining('Fijada 1'),
      expect.stringContaining('Fijada 2'),
      expect.stringContaining('Reciente 1'),
      expect.stringContaining('Reciente 2'),
      expect.stringContaining('Reciente 3'),
    ])
    expect(screen.queryByText('Antigua')).not.toBeInTheDocument()
    expect(within(widget()).getByRole('link', { name: 'Ver el tablón' })).toHaveAttribute('href', '/h/h1/board')
  })

  it('vacío: dice que no hay notas y enlaza al tablón', async () => {
    signIn(ana)
    mockHousehold()
    renderApp('/h/h1')
    expect(await screen.findByText('Aún no hay notas.')).toBeInTheDocument()
    expect(within(widget()).getByRole('link', { name: 'Escribir una nota' })).toHaveAttribute('href', '/h/h1/board')
  })

  it('error esperado: aviso en línea dentro del widget', async () => {
    signIn(ana)
    mockHousehold('member', apiError(0, 'Failed to fetch'))
    renderApp('/h/h1')
    await waitFor(() => expect(within(widget()).getByRole('alert')).toHaveTextContent(/No se puede conectar/))
  })

  it('carga: esqueleto', async () => {
    signIn(ana)
    mockHousehold()
    vi.spyOn(notesApi(), 'getFullList').mockReturnValue(new Promise(() => {}))
    renderApp('/h/h1')
    expect(await screen.findByText('Cargando notas…')).toBeInTheDocument()
  })
})
