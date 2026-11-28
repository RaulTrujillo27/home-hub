import { fireEvent, screen, waitFor } from '@testing-library/react'
import { pb } from '../../lib/pb'
import { queryClient } from '../../lib/queryClient'
import { apiError, fakeToken, renderApp, signIn } from '../../test/utils'
import { forgetHashSecret } from './session'

const users = () => pb.collection('users')

function type(label: RegExp, value: string) {
  fireEvent.change(screen.getByLabelText(label), { target: { value } })
}

function authed(record: Record<string, unknown>) {
  return async () => {
    pb.authStore.save(fakeToken(String(record.id)), { collectionName: 'users', ...record } as never)
    return { token: pb.authStore.token, record } as never
  }
}

// "/" is now the household selector: no network in these auth tests.
beforeEach(() => {
  vi.spyOn(pb.collection('memberships'), 'getFullList').mockResolvedValue([])
})

afterEach(() => {
  vi.restoreAllMocks()
  pb.authStore.clear()
  queryClient.clear()
  forgetHashSecret()
  window.history.replaceState(null, '', '/')
})

describe('guardas de ruta', () => {
  it('sin sesión, la home lleva a /login recordando el destino', async () => {
    const router = renderApp('/')
    expect(await screen.findByRole('heading', { name: 'Entrar' })).toBeInTheDocument()
    expect(router.state.location.pathname).toBe('/login')
  })

  it('con sesión, la home muestra quién ha entrado y permite salir', async () => {
    signIn({ id: 'u1', email: 'ana@example.com', name: 'Ana' })
    renderApp('/')
    expect(await screen.findByText(/Ana/)).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'Cerrar sesión' }))
    expect(await screen.findByRole('heading', { name: 'Entrar' })).toBeInTheDocument()
    expect(pb.authStore.isValid).toBe(false)
  })

  it('con sesión, /login lleva directamente al destino', async () => {
    signIn()
    const router = renderApp('/login')
    await waitFor(() => expect(router.state.location.pathname).toBe('/'))
  })
})

describe('/login', () => {
  it('email → código → entra y vuelve al destino seguro', async () => {
    const request = vi.spyOn(users(), 'requestOTP').mockResolvedValue({ otpId: 'otp1' })
    const auth = vi.spyOn(users(), 'authWithOTP').mockImplementation(authed({ id: 'u1', email: 'ana@example.com', name: 'Ana' }))
    const router = renderApp('/login?redirect=%2F')

    const email = await screen.findByLabelText(/email/i)
    expect(email).toHaveAttribute('autocomplete', 'email')
    type(/email/i, '  Ana@Example.com ')
    fireEvent.click(screen.getByRole('button', { name: 'Enviarme un código' }))

    const code = await screen.findByLabelText(/código/i)
    expect(request).toHaveBeenCalledWith('ana@example.com', expect.anything())
    expect(code).toHaveAttribute('autocomplete', 'one-time-code')
    expect(code).toHaveAttribute('inputmode', 'numeric')
    type(/código/i, '123456')
    fireEvent.click(screen.getByRole('button', { name: 'Entrar' }))

    await waitFor(() => expect(router.state.location.pathname).toBe('/'))
    expect(auth).toHaveBeenCalledWith('otp1', '123456')
  })

  it('muestra en español el error de código, asociado al campo', async () => {
    vi.spyOn(users(), 'requestOTP').mockResolvedValue({ otpId: 'otp1' })
    vi.spyOn(users(), 'authWithOTP').mockRejectedValue(apiError(400, 'Invalid or expired OTP'))
    renderApp('/login')
    await screen.findByLabelText(/email/i)
    type(/email/i, 'ana@example.com')
    fireEvent.click(await screen.findByRole('button', { name: 'Enviarme un código' }))
    await screen.findByLabelText(/código/i); type(/código/i, '000000')
    fireEvent.click(screen.getByRole('button', { name: 'Entrar' }))

    const alert = await screen.findByText(/no es válido o ha caducado/)
    const input = screen.getByLabelText(/código/i)
    expect(input).toHaveAttribute('aria-invalid', 'true')
    expect(input.getAttribute('aria-describedby')).toContain(alert.id)
  })

  it('permite reenviar el código', async () => {
    const request = vi.spyOn(users(), 'requestOTP').mockResolvedValueOnce({ otpId: 'a' }).mockResolvedValueOnce({ otpId: 'b' })
    const auth = vi.spyOn(users(), 'authWithOTP').mockImplementation(authed({ id: 'u1', email: 'ana@example.com' }))
    renderApp('/login')
    await screen.findByLabelText(/email/i)
    type(/email/i, 'ana@example.com')
    fireEvent.click(await screen.findByRole('button', { name: 'Enviarme un código' }))
    fireEvent.click(await screen.findByRole('button', { name: 'Reenviar código' }))
    expect(await screen.findByText(/Te hemos enviado un código nuevo/)).toBeInTheDocument()
    expect(request).toHaveBeenCalledTimes(2)
    type(/código/i, '123456')
    fireEvent.click(screen.getByRole('button', { name: 'Entrar' }))
    await waitFor(() => expect(auth).toHaveBeenCalledWith('b', '123456'))
  })

  it('ignora un destino externo', async () => {
    vi.spyOn(users(), 'requestOTP').mockResolvedValue({ otpId: 'o' })
    vi.spyOn(users(), 'authWithOTP').mockImplementation(authed({ id: 'u1', email: 'a@b.es' }))
    const router = renderApp('/login?redirect=%2F%2Fevil.example')
    await screen.findByLabelText(/email/i)
    type(/email/i, 'a@b.es')
    fireEvent.click(await screen.findByRole('button', { name: 'Enviarme un código' }))
    await screen.findByLabelText(/código/i); type(/código/i, '123456')
    fireEvent.click(screen.getByRole('button', { name: 'Entrar' }))
    await waitFor(() => expect(router.state.location.href).toBe('/'))
  })
})

describe('/join', () => {
  it('sin código muestra el estado vacío', async () => {
    window.history.replaceState(null, '', '/join')
    renderApp('/join')
    expect(await screen.findByText(/enlace no está completo/)).toBeInTheDocument()
  })

  it('lee el código del fragmento, lo borra y lo envía en el body; luego pide el código de acceso', async () => {
    window.history.replaceState(null, '', '/join#S3CR3T')
    const send = vi.spyOn(pb, 'send').mockResolvedValue({ ok: true })
    const request = vi.spyOn(users(), 'requestOTP').mockResolvedValue({ otpId: 'otp1' })
    renderApp('/join')

    await screen.findByLabelText(/tu email/i)
    expect(window.location.href).not.toContain('S3CR3T')
    type(/tu email/i, 'eva@example.com')
    type(/tu nombre/i, 'Eva')
    type(/nombre de la casa/i, 'Casa Eva')
    fireEvent.click(screen.getByRole('button', { name: 'Crear mi casa' }))

    expect(await screen.findByLabelText(/código/i)).toBeInTheDocument()
    expect(send).toHaveBeenCalledWith('/api/hub/join', {
      method: 'POST',
      body: {
        code: 'S3CR3T',
        email: 'eva@example.com',
        name: 'Eva',
        household: { name: 'Casa Eva', icon: '', timezone: expect.any(String), currency: 'EUR' },
      },
    })
    expect(request).toHaveBeenCalledWith('eva@example.com', expect.anything())
  })

  it('muestra el error del servidor', async () => {
    window.history.replaceState(null, '', '/join#bad')
    vi.spyOn(pb, 'send').mockRejectedValue(apiError(400, 'Código no válido'))
    renderApp('/join')
    await screen.findByLabelText(/tu email/i); type(/tu email/i, 'eva@example.com')
    type(/tu nombre/i, 'Eva')
    type(/nombre de la casa/i, 'Casa')
    fireEvent.click(screen.getByRole('button', { name: 'Crear mi casa' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('Código no válido')
  })
})

describe('/access', () => {
  it('sin token muestra el estado vacío', async () => {
    window.history.replaceState(null, '', '/access')
    renderApp('/access')
    expect(await screen.findByText(/enlace no está completo/)).toBeInTheDocument()
  })

  it('canjea el token del fragmento y entra', async () => {
    window.history.replaceState(null, '', '/access#T0K3N')
    const send = vi.spyOn(pb, 'send').mockResolvedValue({ token: fakeToken('u9'), record: { id: 'u9', collectionName: 'users', email: 'x@y.es' } })
    const router = renderApp('/access')
    fireEvent.click(await screen.findByRole('button', { name: 'Entrar en mi cuenta' }))
    await waitFor(() => expect(router.state.location.pathname).toBe('/'))
    expect(window.location.href).not.toContain('T0K3N')
    expect(send).toHaveBeenCalledWith('/api/hub/access', { method: 'POST', body: { token: 'T0K3N' } })
    expect(pb.authStore.record?.id).toBe('u9')
  })

  it('enlace caducado → error en español', async () => {
    window.history.replaceState(null, '', '/access#old')
    vi.spyOn(pb, 'send').mockRejectedValue(apiError(400, 'Enlace no válido o caducado'))
    renderApp('/access')
    fireEvent.click(await screen.findByRole('button', { name: 'Entrar en mi cuenta' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('Enlace no válido o caducado')
  })
})
