import { fireEvent, render, screen } from '@testing-library/react'
import { UpdateNotice } from './UpdateNotice'

type RegisterOptions = { onRegisteredSW?: (url: string, registration: ServiceWorkerRegistration | undefined) => void }

const sw = vi.hoisted(() => ({ needRefresh: false, update: vi.fn(async () => {}), options: undefined as unknown }))

vi.mock('virtual:pwa-register/react', () => ({
  useRegisterSW: (options: unknown) => {
    sw.options = options
    return {
      needRefresh: [sw.needRefresh, () => {}],
      offlineReady: [false, () => {}],
      updateServiceWorker: sw.update,
    }
  },
}))

afterEach(() => {
  sw.needRefresh = false
  sw.options = undefined
  sw.update.mockClear()
  vi.useRealTimers()
})

describe('aviso de versión nueva', () => {
  it('sin versión nueva no muestra nada', () => {
    render(<UpdateNotice />)
    expect(screen.queryByText('Hay una versión nueva')).not.toBeInTheDocument()
  })

  it('con versión nueva avisa y solo actualiza cuando la persona pulsa «Actualizar»', () => {
    sw.needRefresh = true
    render(<UpdateNotice />)
    expect(screen.getByRole('status')).toHaveTextContent('Hay una versión nueva')
    expect(sw.update).not.toHaveBeenCalled()
    fireEvent.click(screen.getByRole('button', { name: 'Actualizar' }))
    expect(sw.update).toHaveBeenCalledWith(true)
  })

  it('si el service worker se registra otra vez no acumula comprobaciones horarias', () => {
    vi.useFakeTimers()
    render(<UpdateNotice />)
    const { onRegisteredSW } = sw.options as RegisterOptions
    const registration = { update: vi.fn(async () => {}) } as unknown as ServiceWorkerRegistration
    onRegisteredSW!('/sw.js', registration)
    onRegisteredSW!('/sw.js', registration)
    vi.advanceTimersByTime(60 * 60 * 1000)
    expect(registration.update).toHaveBeenCalledTimes(1)
  })
})
