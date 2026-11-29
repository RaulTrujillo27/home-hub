import { fireEvent, screen, waitFor, within } from '@testing-library/react'
import { pb } from '../../lib/pb'
import { queryClient } from '../../lib/queryClient'
import { apiError, renderApp, signIn } from '../../test/utils'

const admin = { id: 'a1', email: 'admin@example.com', name: 'Admin', platform_role: 'admin' }
const casa = {
  id: 'h1',
  name: 'Casa Pérez',
  icon: '🏡',
  timezone: 'Europe/Madrid',
  currency: 'EUR',
  created: '2026-05-03 10:00:00.000Z',
  members: [
    { userId: 'u1', name: 'Ana', email: 'ana@example.com', role: 'owner', nickname: 'Anita' },
    { userId: 'u2', name: 'Luis', email: 'luis@example.com', role: 'member', nickname: '' },
  ],
}
const ana = { id: 'u1', name: 'Ana', email: 'ana@example.com', created: '2026-05-03 10:00:00.000Z', households: [{ id: 'h1', name: 'Casa Pérez', role: 'owner' }] }
const activeCode = {
  id: 'c1', created: '2026-11-20 10:00:00.000Z', created_by: 'a1', expires_at: '2026-12-04 10:00:00.000Z', status: 'active', used_by: '', used_at: '', household: '',
}
const usedCode = { ...activeCode, id: 'c2', status: 'used', used_by: 'u1', used_at: '2026-11-21 10:00:00.000Z', household: 'h1' }

type Handler = (body: unknown) => unknown
type Routes = Record<string, Handler | unknown>

/** pb.send mock keyed by "METHOD path"; a handler may return, throw or return an Error to reject. */
function mockSend(routes: Routes = {}) {
  const defaults: Routes = {
    'GET /api/hub/admin/households': [casa],
    'GET /api/hub/admin/users': [ana],
    'GET /api/hub/admin/household-codes': [activeCode, usedCode],
  }
  const all = { ...defaults, ...routes }
  return vi.spyOn(pb, 'send').mockImplementation((async (path: string, opts?: { method?: string; body?: unknown }) => {
    const key = `${opts?.method ?? 'GET'} ${path}`
    if (!(key in all)) throw new Error(`unmocked ${key}`)
    const r = all[key]
    const value = typeof r === 'function' ? (r as Handler)(opts?.body) : r
    if (value instanceof Error) throw value
    return value
  }) as never)
}

function type(label: string | RegExp, value: string) {
  fireEvent.change(screen.getByLabelText(label), { target: { value } })
}

async function tab(name: string) {
  fireEvent.click(await screen.findByRole('tab', { name }))
}

afterEach(() => {
  vi.restoreAllMocks()
  pb.authStore.clear()
  queryClient.clear()
  localStorage.clear()
})

describe('acceso al panel de administración', () => {
  it('un usuario normal no puede entrar en /admin y no ve el enlace', async () => {
    signIn({ id: 'u1', email: 'ana@example.com', name: 'Ana', platform_role: 'user' })
    const send = mockSend()
    vi.spyOn(pb.collection('memberships'), 'getFullList').mockResolvedValue([] as never)
    const router = renderApp('/admin')
    expect(await screen.findByRole('heading', { name: 'Aún no perteneces a ninguna casa' })).toBeInTheDocument()
    expect(router.state.location.pathname).toBe('/')
    expect(screen.queryByRole('link', { name: /administración/i })).not.toBeInTheDocument()
    expect(send).not.toHaveBeenCalled()
  })

  it('el admin ve el enlace al panel en el selector y entra', async () => {
    signIn(admin)
    mockSend()
    vi.spyOn(pb.collection('memberships'), 'getFullList').mockResolvedValue([] as never)
    const router = renderApp('/?switch=true')
    fireEvent.click(await screen.findByRole('link', { name: 'Panel de administración' }))
    expect(await screen.findByRole('heading', { name: 'Administración' })).toBeInTheDocument()
    expect(router.state.location.pathname).toBe('/admin')
  })
})

describe('casas', () => {
  it('muestra carga y luego las casas con sus miembros', async () => {
    signIn(admin)
    mockSend()
    renderApp('/admin')
    expect(await screen.findByText('Cargando casas…')).toBeInTheDocument()
    const card = (await screen.findByRole('heading', { name: /Casa Pérez/ })).closest('li')!
    expect(within(card).getByText('Europe/Madrid · EUR')).toBeInTheDocument()
    expect(within(card).getByText(/Anita/)).toBeInTheDocument()
    expect(within(card).getByText('luis@example.com')).toBeInTheDocument()
  })

  it('estado vacío sin casas', async () => {
    signIn(admin)
    mockSend({ 'GET /api/hub/admin/households': [] })
    renderApp('/admin')
    expect(await screen.findByText('Todavía no hay casas.')).toBeInTheDocument()
  })

  it('error esperado en línea con reintento', async () => {
    signIn(admin)
    mockSend({ 'GET /api/hub/admin/households': () => apiError(403, 'Solo el admin de plataforma puede ver todas las casas y usuarios') })
    renderApp('/admin')
    expect(await screen.findByText('Solo el admin de plataforma puede ver todas las casas y usuarios')).toBeInTheDocument()
    expect(screen.getAllByRole('button', { name: 'Reintentar' }).length).toBeGreaterThan(0)
  })

  it('crea una casa con los valores por defecto y muestra en línea los errores 400', async () => {
    signIn(admin)
    let calls = 0
    const send = mockSend({
      'POST /api/hub/households': () => (++calls === 1 ? apiError(400, 'La moneda no es válida (usa un código ISO 4217, p. ej. EUR)') : { id: 'h9', name: 'Abuelos' }),
    })
    renderApp('/admin')
    fireEvent.click(await screen.findByRole('button', { name: 'Nueva casa' }))
    type('Nombre de la casa', 'Abuelos')
    fireEvent.click(screen.getByRole('button', { name: 'Crear casa' }))
    expect(await screen.findByText('La moneda no es válida (usa un código ISO 4217, p. ej. EUR)')).toBeInTheDocument()
    expect(send).toHaveBeenCalledWith('/api/hub/households', {
      method: 'POST',
      body: { name: 'Abuelos', icon: '', timezone: 'Europe/Madrid', currency: 'EUR' },
    })
    fireEvent.click(screen.getByRole('button', { name: 'Crear casa' }))
    await waitFor(() => expect(screen.queryByRole('button', { name: 'Crear casa' })).not.toBeInTheDocument())
    expect(screen.getByRole('status')).toHaveTextContent('Casa «Abuelos» creada.')
  })

  it('nombra y quita owner', async () => {
    signIn(admin)
    const send = mockSend({
      'PATCH /api/hub/households/h1/members/u2/role': { id: 'm2', role: 'owner' },
      'PATCH /api/hub/households/h1/members/u1/role': () => apiError(404, 'No es miembro de esta casa'),
    })
    renderApp('/admin')
    // Wait for the list to be loaded and settled before acting on it.
    await screen.findByRole('heading', { name: /Casa Pérez/ })
    fireEvent.click(await screen.findByRole('button', { name: 'Nombrar owner a Luis' }))
    await waitFor(() =>
      expect(send).toHaveBeenCalledWith('/api/hub/households/h1/members/u2/role', { method: 'PATCH', body: { role: 'owner' } }),
    )
    // The mutation has settled once its button is enabled again (not «Guardando…»).
    await waitFor(() => expect(screen.getByRole('button', { name: 'Nombrar owner a Luis' })).toBeEnabled())
    fireEvent.click(screen.getByRole('button', { name: 'Quitar owner a Anita' }))
    expect(await screen.findByText('No es miembro de esta casa')).toBeInTheDocument()
    expect(send).toHaveBeenCalledWith('/api/hub/households/h1/members/u1/role', { method: 'PATCH', body: { role: 'member' } })
  })
})

describe('usuarios', () => {
  it('lista nombre, email, casas y fecha de alta', async () => {
    signIn(admin)
    mockSend()
    renderApp('/admin')
    await tab('Usuarios')
    const card = (await screen.findByRole('heading', { name: 'Ana' })).closest('li')!
    expect(within(card).getByText('ana@example.com')).toBeInTheDocument()
    expect(within(card).getByText('Casa Pérez (owner)')).toBeInTheDocument()
    expect(within(card).getByText(/3 may 2026/)).toBeInTheDocument()
  })

  it('estado vacío sin usuarios', async () => {
    signIn(admin)
    mockSend({ 'GET /api/hub/admin/users': [] })
    renderApp('/admin')
    await tab('Usuarios')
    expect(await screen.findByText('Todavía no hay usuarios.')).toBeInTheDocument()
  })

  it('el enlace de acceso se muestra una vez y desaparece al ocultarlo', async () => {
    signIn(admin)
    const link = 'https://hub.example.com/access#secret-token'
    mockSend({ 'POST /api/hub/admin/access-links/u1': { link, expiresAt: '2026-11-29T10:00:00Z' } })
    renderApp('/admin')
    await tab('Usuarios')
    fireEvent.click(await screen.findByRole('button', { name: 'Crear enlace de acceso para Ana' }))
    const field = await screen.findByLabelText('Enlace de acceso de Ana')
    expect(field).toHaveValue(link)
    expect(field).toHaveAttribute('readonly')
    expect(screen.getByText(/Envíalo solo a Ana/)).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'Ocultar enlace' }))
    await waitFor(() => expect(screen.queryByDisplayValue(link)).not.toBeInTheDocument())
    expect(JSON.stringify(localStorage)).not.toContain('secret-token')
    expect(JSON.stringify(queryClient.getMutationCache().getAll().map((m) => m.state.data))).not.toContain('secret-token')
  })
})

describe('códigos de creación de casa', () => {
  it('lista los códigos con su estado', async () => {
    signIn(admin)
    mockSend()
    renderApp('/admin')
    await tab('Códigos')
    const list = await screen.findByRole('list', { name: 'Códigos creados' })
    expect(within(list).getByText('Activo')).toBeInTheDocument()
    expect(within(list).getByText('Usado')).toBeInTheDocument()
  })

  it('estado vacío sin códigos', async () => {
    signIn(admin)
    mockSend({ 'GET /api/hub/admin/household-codes': [] })
    renderApp('/admin')
    await tab('Códigos')
    expect(await screen.findByText('Todavía no has creado códigos.')).toBeInTheDocument()
  })

  it('crea un código: muestra enlace y QR una sola vez', async () => {
    signIn(admin)
    const link = 'https://hub.example.com/join#plain-code'
    const send = mockSend({
      'POST /api/hub/admin/household-codes': { id: 'c3', code: 'plain-code', link, expiresAt: '2026-12-05 10:00:00.000Z' },
    })
    renderApp('/admin')
    await tab('Códigos')
    type('Caduca en (días)', '7')
    fireEvent.click(screen.getByRole('button', { name: 'Crear código' }))
    expect(await screen.findByLabelText('Enlace para crear la casa')).toHaveValue(link)
    expect(screen.getByRole('img', { name: 'Código QR del enlace para crear la casa' })).toBeInTheDocument()
    expect(send).toHaveBeenCalledWith('/api/hub/admin/household-codes', { method: 'POST', body: { expiresInDays: 7 } })
    fireEvent.click(screen.getByRole('button', { name: 'Ocultar enlace y QR' }))
    await waitFor(() => expect(screen.queryByDisplayValue(link)).not.toBeInTheDocument())
    expect(screen.queryByRole('img', { name: /Código QR/ })).not.toBeInTheDocument()
    expect(JSON.stringify(queryClient.getMutationCache().getAll().map((m) => m.state.data))).not.toContain('plain-code')
  })

  it('valida los días en línea y muestra errores 400 del servidor', async () => {
    signIn(admin)
    const send = mockSend({ 'POST /api/hub/admin/household-codes': () => apiError(400, 'La caducidad debe estar entre 1 y 90 días') })
    renderApp('/admin')
    await tab('Códigos')
    type('Caduca en (días)', '0')
    fireEvent.click(screen.getByRole('button', { name: 'Crear código' }))
    expect(await screen.findByText('Indica un número de días entre 1 y 90.')).toBeInTheDocument()
    expect(send).not.toHaveBeenCalledWith('/api/hub/admin/household-codes', expect.objectContaining({ method: 'POST' }))
    type('Caduca en (días)', '30')
    fireEvent.click(screen.getByRole('button', { name: 'Crear código' }))
    expect(await screen.findByText('La caducidad debe estar entre 1 y 90 días')).toBeInTheDocument()
  })

  it('revocar pide confirmación', async () => {
    signIn(admin)
    const send = mockSend({ 'DELETE /api/hub/admin/household-codes/c1': undefined })
    renderApp('/admin')
    await tab('Códigos')
    fireEvent.click(await screen.findByRole('button', { name: /Revocar código/ }))
    expect(send).not.toHaveBeenCalledWith('/api/hub/admin/household-codes/c1', expect.anything())
    fireEvent.click(screen.getByRole('button', { name: 'Cancelar' }))
    fireEvent.click(screen.getByRole('button', { name: /Revocar código/ }))
    fireEvent.click(screen.getByRole('button', { name: 'Sí, revocar' }))
    await waitFor(() => expect(send).toHaveBeenCalledWith('/api/hub/admin/household-codes/c1', { method: 'DELETE' }))
  })
})
