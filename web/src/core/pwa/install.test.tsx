import { act, fireEvent, render, screen } from '@testing-library/react'
import { InstallGuide } from './InstallGuide'
import { InstallNotice } from './InstallNotice'
import { isIos, isStandalone, listenForInstallPrompt } from './install'

const IPHONE = 'Mozilla/5.0 (iPhone; CPU iPhone OS 18_0 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/18.0 Mobile/15E148 Safari/604.1'
const IPAD_DESKTOP = 'Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/18.0 Safari/605.1.15'
const ANDROID = 'Mozilla/5.0 (Linux; Android 15; Pixel 8) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/140.0 Mobile Safari/537.36'

const overridden: [object, string][] = []
function stub(target: object, key: string, value: unknown) {
  Object.defineProperty(target, key, { value, configurable: true })
  overridden.push([target, key])
}

function device({ ua = ANDROID, touch = 5, standalone = false }: { ua?: string; touch?: number; standalone?: boolean } = {}) {
  stub(navigator, 'userAgent', ua)
  stub(navigator, 'maxTouchPoints', touch)
  stub(window, 'matchMedia', (q: string) => ({ matches: standalone && q.includes('standalone'), media: q, addEventListener() {}, removeEventListener() {} }))
}

/** Fires Chrome's beforeinstallprompt with a controllable user choice. */
function offerInstall(outcome: 'accepted' | 'dismissed' = 'accepted') {
  const event = new Event('beforeinstallprompt', { cancelable: true }) as Event & { prompt: () => Promise<void>; userChoice: Promise<unknown> }
  event.prompt = vi.fn(async () => {})
  event.userChoice = Promise.resolve({ outcome, platform: 'web' })
  act(() => {
    window.dispatchEvent(event)
  })
  return event
}

let stopListening = () => {}
beforeEach(() => {
  stopListening = listenForInstallPrompt(window)
})

afterEach(() => {
  stopListening()
  for (const [target, key] of overridden.splice(0)) delete (target as Record<string, unknown>)[key]
  localStorage.clear()
})

describe('detección de plataforma', () => {
  it.each([
    [IPHONE, 5, true],
    [IPAD_DESKTOP, 5, true],
    [IPAD_DESKTOP, 0, false],
    [ANDROID, 5, false],
  ])('isIos(%s, %i) → %s', (ua, touch, expected) => {
    expect(isIos(ua, touch)).toBe(expected)
  })

  it('instalada: display-mode standalone o navigator.standalone (iOS)', () => {
    device({ standalone: true })
    expect(isStandalone(window)).toBe(true)
    device()
    expect(isStandalone(window)).toBe(false)
    stub(navigator, 'standalone', true)
    expect(isStandalone(window)).toBe(true)
  })
})

describe('aviso de instalación en el panel', () => {
  it('iPhone sin instalar: pasos Compartir → Añadir a pantalla de inicio, y se puede descartar para siempre', () => {
    device({ ua: IPHONE })
    const { unmount } = render(<InstallNotice />)
    const notice = screen.getByRole('region', { name: 'Instala Hub Familiar' })
    expect(notice).toHaveTextContent('Compartir')
    expect(notice).toHaveTextContent('Añadir a pantalla de inicio')
    fireEvent.click(screen.getByRole('button', { name: 'Ahora no' }))
    expect(screen.queryByRole('region', { name: 'Instala Hub Familiar' })).not.toBeInTheDocument()
    unmount()
    render(<InstallNotice />)
    expect(screen.queryByRole('region', { name: 'Instala Hub Familiar' })).not.toBeInTheDocument()
  })

  it('Android con beforeinstallprompt: botón «Instalar» que abre el diálogo del navegador', async () => {
    device()
    render(<InstallNotice />)
    expect(screen.queryByRole('button', { name: 'Instalar' })).not.toBeInTheDocument()
    const event = offerInstall()
    expect(event.defaultPrevented).toBe(true)
    fireEvent.click(screen.getByRole('button', { name: 'Instalar' }))
    expect(event.prompt).toHaveBeenCalledTimes(1)
    // Accepted: the browser installs it and the notice goes away.
    expect(await screen.findByText(/se ha instalado/)).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Instalar' })).not.toBeInTheDocument()
  })

  it('ya instalada o sin forma de instalar: no molesta', () => {
    device({ ua: IPHONE, standalone: true })
    const { unmount } = render(<InstallNotice />)
    expect(screen.queryByRole('region', { name: 'Instala Hub Familiar' })).not.toBeInTheDocument()
    unmount()
    device({ ua: ANDROID })
    render(<InstallNotice />)
    expect(screen.queryByRole('region', { name: 'Instala Hub Familiar' })).not.toBeInTheDocument()
  })
})

describe('guía de instalación en ajustes', () => {
  it('iPhone: muestra los pasos aunque se descartara el aviso', () => {
    device({ ua: IPHONE })
    localStorage.setItem('hub.device.installNoticeDismissed', '1')
    render(<InstallGuide />)
    expect(screen.getByRole('heading', { name: 'Instalar la app' })).toBeInTheDocument()
    expect(screen.getByText(/Compartir/)).toBeInTheDocument()
    expect(screen.getByText(/Añadir a pantalla de inicio/)).toBeInTheDocument()
  })

  it('Android: botón «Instalar» cuando el navegador lo ofrece; si no, indicaciones del menú', () => {
    device()
    render(<InstallGuide />)
    expect(screen.getByText(/menú del navegador/)).toBeInTheDocument()
    offerInstall('dismissed')
    expect(screen.getByRole('button', { name: 'Instalar' })).toBeInTheDocument()
  })

  it('instalada: lo dice y no ofrece nada más', () => {
    device({ standalone: true })
    render(<InstallGuide />)
    expect(screen.getByText(/Ya estás usando la app instalada/)).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Instalar' })).not.toBeInTheDocument()
  })
})
