import { fireEvent, screen, waitFor, within } from '@testing-library/react'
import { pb } from '../../lib/pb'
import { queryClient } from '../../lib/queryClient'
import { apiError, hubCalls, mockActivity, mockHubSend, renderApp, signIn } from '../../test/utils'

const LAST = 'hub.lastHousehold'
const casaA = { id: 'h1', collectionId: 'c', collectionName: 'households', name: 'Casa Pérez', icon: '🏡', timezone: 'Europe/Madrid', currency: 'EUR' }
const casaB = { ...casaA, id: 'h2', name: 'Abuelos', icon: '' }
const ana = { id: 'u1', name: 'Ana', birthday: '', allergies: ['Gluten'], dislikes: [] }
const luis = { id: 'u2', name: 'Luis', birthday: '1990-05-03 00:00:00.000Z', allergies: ['Nueces'], dislikes: ['Coliflor'] }

function mem(id: string, user: { id: string }, household: { id: string }, extra: Record<string, unknown> = {}) {
  return { id, user: user.id, household: household.id, role: 'member', nickname: '', relation: '', color: '', expand: { user, household }, ...extra }
}

type Mock = { mine?: (typeof casaA)[]; members?: ReturnType<typeof mem>[]; household?: typeof casaA | Error }

function mockApi({ mine = [casaA], members = [mem('m1', ana, casaA)], household = casaA }: Mock = {}) {
  vi.spyOn(pb.collection('memberships'), 'getFullList').mockImplementation((async (opts?: { expand?: string }) =>
    opts?.expand === 'household' ? mine.map((h, i) => mem(`mine${i}`, ana, h)) : [...members]) as never)
  vi.spyOn(pb.collection('households'), 'getOne').mockImplementation((async (id: string) => {
    if (household instanceof Error) throw household
    return { ...household, id }
  }) as never)
  // The household shell also loads the modules (GET via pb.send) and the panel's activity.
  mockHubSend()
  mockActivity()
}

function type(label: string | RegExp, value: string) {
  fireEvent.change(screen.getByLabelText(label), { target: { value } })
}

const anaRecord = { id: 'u1', email: 'ana@example.com', name: 'Ana', birthday: '', allergies: ['Gluten'], dislikes: [] }

afterEach(() => {
  vi.restoreAllMocks()
  pb.authStore.clear()
  queryClient.clear()
  localStorage.clear()
})

describe('selector de casa', () => {
  it('sin casas muestra el estado vacío, no un error', async () => {
    signIn(anaRecord)
    mockApi({ mine: [] })
    renderApp('/')
    expect(await screen.findByRole('heading', { name: 'Aún no perteneces a ninguna casa' })).toBeInTheDocument()
    expect(screen.queryByRole('alert')).not.toBeInTheDocument()
  })

  it('entra en la última casa recordada si sigue siendo accesible', async () => {
    localStorage.setItem(LAST, 'h2')
    signIn(anaRecord)
    mockApi({ mine: [casaA, casaB], household: casaB })
    const router = renderApp('/')
    await waitFor(() => expect(router.state.location.pathname).toBe('/h/h2'))
    expect(await screen.findByRole('heading', { name: 'Panel' })).toBeInTheDocument()
  })

  it('olvida una casa recordada a la que ya no pertenece y muestra la lista', async () => {
    localStorage.setItem(LAST, 'hX')
    signIn(anaRecord)
    mockApi({ mine: [casaA, casaB] })
    renderApp('/')
    expect(await screen.findByRole('link', { name: /Abuelos/ })).toBeInTheDocument()
    expect(screen.getByRole('link', { name: /Casa Pérez/ })).toBeInTheDocument()
    expect(localStorage.getItem(LAST)).toBeNull()
  })

  it('al elegir una casa la recuerda', async () => {
    signIn(anaRecord)
    mockApi({ mine: [casaA, casaB], household: casaB })
    const router = renderApp('/')
    fireEvent.click(await screen.findByRole('link', { name: /Abuelos/ }))
    expect(await screen.findByRole('heading', { name: 'Panel' })).toBeInTheDocument()
    expect(router.state.location.pathname).toBe('/h/h2')
    expect(localStorage.getItem(LAST)).toBe('h2')
  })

  it('si la casa ya no es accesible (404) la olvida y vuelve al selector', async () => {
    localStorage.setItem(LAST, 'h1')
    signIn(anaRecord)
    mockApi({ mine: [casaB, { ...casaA, id: 'h3', name: 'Amigos' }], household: apiError(404, 'The requested resource wasn\'t found.') })
    const router = renderApp('/h/h1')
    expect(await screen.findByRole('link', { name: /Amigos/ })).toBeInTheDocument()
    expect(router.state.location.pathname).toBe('/')
    expect(localStorage.getItem(LAST)).toBeNull()
    expect(screen.getByText('No tienes acceso a esa casa o ya no existe.')).toBeInTheDocument()
  })
})

describe('La casa', () => {
  it('muestra los datos y los miembros con su perfil; un miembro no puede editar', async () => {
    signIn(anaRecord)
    mockApi({
      members: [mem('m1', ana, casaA, { nickname: 'Anita', color: '#2563EB' }), mem('m2', luis, casaA, { role: 'owner', relation: 'Padre' })],
    })
    renderApp('/h/h1/casa')
    expect(await screen.findByText('Anita (tú)')).toBeInTheDocument()
    const card = screen.getByText('Luis').closest('li')!
    expect(within(card).getByText(/Padre/)).toBeInTheDocument()
    expect(within(card).getByText('3 de mayo')).toBeInTheDocument()
    expect(within(card).getByText('Nueces')).toBeInTheDocument()
    expect(within(card).getByText('Coliflor')).toBeInTheDocument()
    expect(screen.getByText('Europe/Madrid')).toBeInTheDocument()
    expect(screen.getByText('EUR')).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Editar datos' })).not.toBeInTheDocument()
  })

  it('cada miembro lleva su Avatar con iniciales sobre el color de su membership', async () => {
    signIn(anaRecord)
    mockApi({ members: [mem('m1', ana, casaA, { nickname: 'Anita', color: '#2563EB' })] })
    renderApp('/h/h1/casa')
    const card = (await screen.findByText('Anita (tú)')).closest('li')!
    const avatar = within(card).getByText('A')
    expect(avatar).toHaveAttribute('aria-hidden', 'true')
    expect(avatar).toHaveStyle({ backgroundColor: '#2563EB' })
  })

  it('el admin de plataforma puede editar los datos aunque no sea owner', async () => {
    signIn({ ...anaRecord, platform_role: 'admin' })
    mockApi()
    renderApp('/h/h1/casa')
    expect(await screen.findByRole('button', { name: 'Editar datos' })).toBeInTheDocument()
  })

  it('el owner edita los datos y ve en línea los errores del servidor', async () => {
    signIn(anaRecord)
    mockApi({ members: [mem('m1', ana, casaA, { role: 'owner' })] })
    const send = mockHubSend({}, apiError(400, 'La moneda debe ser un código ISO 4217'), { ...casaA, name: 'Casa Nueva' })
    renderApp('/h/h1/casa')
    fireEvent.click(await screen.findByRole('button', { name: 'Editar datos' }))
    type('Nombre de la casa', 'Casa Nueva')
    fireEvent.click(screen.getByRole('button', { name: 'Guardar datos' }))
    expect(await screen.findByText('La moneda debe ser un código ISO 4217')).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'Guardar datos' }))
    await waitFor(() => expect(hubCalls(send)).toHaveLength(2))
    expect(send).toHaveBeenLastCalledWith('/api/hub/households/h1', {
      method: 'PATCH',
      body: { name: 'Casa Nueva', icon: '🏡', timezone: 'Europe/Madrid', currency: 'EUR' },
    })
    expect(await screen.findByRole('link', { name: /Casa Nueva/ })).toBeInTheDocument()
  })
})

describe('perfiles', () => {
  it('guarda el perfil global solo con los campos permitidos', async () => {
    signIn(anaRecord)
    mockApi()
    const update = vi.spyOn(pb.collection('users'), 'update').mockResolvedValue({ ...anaRecord } as never)
    renderApp('/h/h1/profile')
    await screen.findByLabelText('Tu nombre')
    type('Tu nombre', 'Ana María')
    type('Cumpleaños', '1992-02-29')
    type('Alergias', 'Marisco')
    fireEvent.click(screen.getByRole('button', { name: 'Añadir a Alergias' }))
    fireEvent.click(screen.getByRole('button', { name: 'Quitar Gluten' }))
    type('No me gusta', 'Brócoli')
    fireEvent.keyDown(screen.getByLabelText('No me gusta'), { key: 'Enter' })
    fireEvent.click(screen.getByRole('button', { name: 'Guardar perfil' }))
    expect(await screen.findByText('Perfil guardado')).toBeInTheDocument()
    expect(update).toHaveBeenCalledWith('u1', {
      name: 'Ana María',
      birthday: '1992-02-29 00:00:00.000Z',
      allergies: ['Marisco'],
      dislikes: ['Brócoli'],
    })
  })

  it('muestra en línea el error del servidor en el perfil global', async () => {
    signIn(anaRecord)
    mockApi()
    vi.spyOn(pb.collection('users'), 'update').mockRejectedValue(apiError(400, 'La lista de alergias admite como máximo 30 elementos de hasta 50 caracteres'))
    renderApp('/h/h1/profile')
    fireEvent.click(await screen.findByRole('button', { name: 'Guardar perfil' }))
    expect(await screen.findByText(/La lista de alergias admite/)).toBeInTheDocument()
  })

  it('guarda el perfil en esta casa con un color de la paleta', async () => {
    signIn(anaRecord)
    mockApi()
    const send = mockHubSend({}, apiError(400, 'El apodo debe tener como máximo 50 caracteres'), {})
    renderApp('/h/h1/profile')
    await screen.findByLabelText('Apodo')
    type('Apodo', 'Anita')
    type('Relación', 'Madre')
    fireEvent.click(screen.getByRole('radio', { name: 'Azul' }))
    fireEvent.click(screen.getByRole('button', { name: 'Guardar en esta casa' }))
    expect(await screen.findByText('El apodo debe tener como máximo 50 caracteres')).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'Guardar en esta casa' }))
    expect(await screen.findByText('Perfil de la casa guardado')).toBeInTheDocument()
    expect(send).toHaveBeenLastCalledWith('/api/hub/households/h1/profile', {
      method: 'PATCH',
      body: { nickname: 'Anita', relation: 'Madre', color: '#2563EB' },
    })
  })
})

describe('gestión de miembros', () => {
  const owner = () => mem('m1', ana, casaA, { role: 'owner' })

  it('el owner y el admin ven los controles; un miembro no', async () => {
    signIn(anaRecord)
    mockApi({ members: [owner(), mem('m2', luis, casaA)] })
    renderApp('/h/h1/casa')
    expect(await screen.findByRole('button', { name: 'Añadir miembro' })).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Quitar a Luis' })).toBeInTheDocument()
  })

  it('el admin de plataforma ve los controles aunque no sea owner', async () => {
    signIn({ ...anaRecord, platform_role: 'admin' })
    mockApi({ members: [mem('m2', luis, casaA)] })
    renderApp('/h/h1/casa')
    expect(await screen.findByRole('button', { name: 'Quitar a Luis' })).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Añadir miembro' })).toBeInTheDocument()
  })

  it('un miembro normal no ve los controles', async () => {
    signIn(anaRecord)
    mockApi({ members: [mem('m1', ana, casaA), mem('m2', luis, casaA, { role: 'owner' })] })
    renderApp('/h/h1/casa')
    await screen.findByText('Luis')
    expect(screen.queryByRole('button', { name: 'Añadir miembro' })).not.toBeInTheDocument()
    expect(screen.queryByRole('button', { name: /Quitar a/ })).not.toBeInTheDocument()
  })

  it('añade un miembro y recarga la lista', async () => {
    signIn(anaRecord)
    const members = [owner()]
    mockApi({ members })
    const send = mockHubSend({}, () => {
      members.push(mem('m2', luis, casaA))
      return { membership: {}, link: 'https://hub.example.com', emailSent: true }
    })
    renderApp('/h/h1/casa')
    await screen.findByRole('button', { name: 'Añadir miembro' })
    type('Email', 'luis@example.com')
    type('Nombre', 'Luis')
    fireEvent.click(screen.getByRole('button', { name: 'Añadir miembro' }))
    expect(await screen.findByText('Luis')).toBeInTheDocument()
    expect(send).toHaveBeenCalledWith('/api/hub/households/h1/members', { method: 'POST', body: { email: 'luis@example.com', name: 'Luis' } })
    expect(screen.getByLabelText('Email')).toHaveValue('')
  })

  it('si falla el correo de bienvenida muestra el aviso y el enlace para compartir', async () => {
    signIn(anaRecord)
    mockApi({ members: [owner()] })
    mockHubSend({}, { membership: {}, link: 'https://hub.example.com', emailSent: false, message: 'No se ha podido enviar el correo' })
    renderApp('/h/h1/casa')
    await screen.findByRole('button', { name: 'Añadir miembro' })
    type('Email', 'luis@example.com')
    type('Nombre', 'Luis')
    fireEvent.click(screen.getByRole('button', { name: 'Añadir miembro' }))
    expect(await screen.findByText(/No se ha podido enviar el correo/)).toBeInTheDocument()
    expect(screen.getByLabelText('Enlace para compartir')).toHaveValue('https://hub.example.com')
  })

  it('muestra en línea el error del servidor al añadir', async () => {
    signIn(anaRecord)
    mockApi({ members: [owner()] })
    mockHubSend({}, apiError(400, 'Esa persona ya es miembro de la casa'))
    renderApp('/h/h1/casa')
    await screen.findByRole('button', { name: 'Añadir miembro' })
    type('Email', 'luis@example.com')
    fireEvent.click(screen.getByRole('button', { name: 'Añadir miembro' }))
    const error = await screen.findByText('Esa persona ya es miembro de la casa')
    expect(screen.getByLabelText('Email')).toHaveAttribute('aria-describedby', expect.stringContaining(error.id))
  })

  it('quitar pide confirmación: cancelar no hace nada, confirmar llama a DELETE', async () => {
    signIn(anaRecord)
    const members = [owner(), mem('m2', luis, casaA)]
    mockApi({ members })
    const send = mockHubSend({}, () => {
      members.pop()
    })
    renderApp('/h/h1/casa')
    fireEvent.click(await screen.findByRole('button', { name: 'Quitar a Luis' }))
    expect(screen.getByText(/¿Quitar a Luis de la casa\?/)).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'Cancelar' }))
    expect(hubCalls(send)).toHaveLength(0)
    fireEvent.click(screen.getByRole('button', { name: 'Quitar a Luis' }))
    fireEvent.click(screen.getByRole('button', { name: 'Sí, quitar' }))
    await waitFor(() => expect(screen.queryByText('Luis')).not.toBeInTheDocument())
    expect(send).toHaveBeenCalledWith('/api/hub/households/h1/members/u2', { method: 'DELETE' })
  })

  it('el owner no se quita desde su tarjeta: para eso está «Salir de la casa»', async () => {
    signIn(anaRecord)
    mockApi({ members: [owner(), mem('m2', luis, casaA)] })
    renderApp('/h/h1/casa')
    expect(await screen.findByRole('button', { name: 'Quitar a Luis' })).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Quitar a Ana' })).not.toBeInTheDocument()
  })
})

describe('salir de la casa', () => {
  it('un miembro normal sale tras confirmar y vuelve al selector', async () => {
    localStorage.setItem(LAST, 'h1')
    signIn(anaRecord)
    mockApi({ mine: [casaA, casaB], members: [mem('m1', ana, casaA), mem('m2', luis, casaA, { role: 'owner' })] })
    const send = mockHubSend({}, undefined)
    const router = renderApp('/h/h1/casa')
    fireEvent.click(await screen.findByRole('button', { name: 'Salir de la casa' }))
    const dialog = screen.getByRole('dialog', { name: '¿Salir de Casa Pérez?' })
    fireEvent.click(within(dialog).getByRole('button', { name: 'Cancelar' }))
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
    expect(hubCalls(send)).toHaveLength(0)
    fireEvent.click(screen.getByRole('button', { name: 'Salir de la casa' }))
    fireEvent.click(within(screen.getByRole('dialog')).getByRole('button', { name: 'Sí, salir' }))
    await waitFor(() => expect(router.state.location.pathname).toBe('/'))
    expect(send).toHaveBeenCalledWith('/api/hub/households/h1/members/u1', { method: 'DELETE' })
    expect(localStorage.getItem(LAST)).toBeNull()
  })

  it('el único owner ve en línea el motivo y sigue en la casa', async () => {
    signIn(anaRecord)
    mockApi({ members: [mem('m1', ana, casaA, { role: 'owner' })] })
    mockHubSend({}, apiError(400, 'Eres el único propietario de la casa: nombra a otro propietario antes de salir'))
    const router = renderApp('/h/h1/casa')
    fireEvent.click(await screen.findByRole('button', { name: 'Salir de la casa' }))
    const dialog = screen.getByRole('dialog', { name: '¿Salir de Casa Pérez?' })
    fireEvent.click(within(dialog).getByRole('button', { name: 'Sí, salir' }))
    expect(await within(dialog).findByRole('alert')).toHaveTextContent('Eres el único propietario de la casa: nombra a otro propietario antes de salir')
    expect(router.state.location.pathname).toBe('/h/h1/casa')
  })

  it('el admin de plataforma que no es miembro no ve «Salir de la casa»', async () => {
    signIn({ ...anaRecord, platform_role: 'admin' })
    mockApi({ members: [mem('m2', luis, casaA, { role: 'owner' })] })
    renderApp('/h/h1/casa')
    await screen.findByText('Luis')
    expect(screen.queryByRole('button', { name: 'Salir de la casa' })).not.toBeInTheDocument()
  })
})
