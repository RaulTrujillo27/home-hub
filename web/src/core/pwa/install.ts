import { useCallback, useState, useSyncExternalStore } from 'react'

/** Chrome/Edge (Android, desktop) event that lets the page show its own install button. */
type BeforeInstallPromptEvent = Event & {
  prompt: () => Promise<void>
  userChoice: Promise<{ outcome: 'accepted' | 'dismissed' }>
}

/**
 * - installed: already running as an installed app.
 * - prompt: the browser offers installing now (our "Instalar" button).
 * - ios: iPhone/iPad, installed by hand from the Share menu.
 * - manual: other browsers; at most, the browser menu.
 */
export type InstallState = 'installed' | 'prompt' | 'ios' | 'manual'

let deferred: BeforeInstallPromptEvent | null = null
let justInstalled = false
let version = 0
const listeners = new Set<() => void>()

function emit() {
  version++
  for (const l of listeners) l()
}

/**
 * Captures beforeinstallprompt (it can fire before React mounts, so call this
 * at startup) and appinstalled. Returns a cleanup that also resets the state.
 */
export function listenForInstallPrompt(target: Window = window): () => void {
  const onPrompt = (e: Event) => {
    e.preventDefault() // no mini-infobar: the app shows its own button
    deferred = e as BeforeInstallPromptEvent
    emit()
  }
  const onInstalled = () => {
    deferred = null
    justInstalled = true
    emit()
  }
  target.addEventListener('beforeinstallprompt', onPrompt)
  target.addEventListener('appinstalled', onInstalled)
  return () => {
    target.removeEventListener('beforeinstallprompt', onPrompt)
    target.removeEventListener('appinstalled', onInstalled)
    deferred = null
    justInstalled = false
    emit()
  }
}

/** iPhone/iPod/iPad, including iPadOS, which reports itself as a Mac with touch. */
export function isIos(userAgent: string, maxTouchPoints: number): boolean {
  return /iPhone|iPad|iPod/.test(userAgent) || (/Macintosh/.test(userAgent) && maxTouchPoints > 1)
}

/** Running as an installed app (Android/desktop display-mode, iOS navigator.standalone). */
export function isStandalone(win: Window): boolean {
  const media = typeof win.matchMedia === 'function' && win.matchMedia('(display-mode: standalone)').matches
  return media || (win.navigator as Navigator & { standalone?: boolean }).standalone === true
}

function currentState(): InstallState {
  if (justInstalled || isStandalone(window)) return 'installed'
  if (deferred) return 'prompt'
  if (isIos(navigator.userAgent, navigator.maxTouchPoints ?? 0)) return 'ios'
  return 'manual'
}

function subscribe(cb: () => void) {
  listeners.add(cb)
  return () => {
    listeners.delete(cb)
  }
}

/** Install state of this device and, when the browser offers it, a way to trigger its dialog. */
export function useInstall(): { state: InstallState; install: () => Promise<void> } {
  useSyncExternalStore(subscribe, () => version)
  const install = useCallback(async () => {
    const event = deferred
    if (!event) return
    // The event can only be used once, whatever the person chooses.
    deferred = null
    await event.prompt()
    const { outcome } = await event.userChoice
    if (outcome === 'accepted') justInstalled = true
    emit()
  }, [])
  return { state: currentState(), install }
}

/** Device preference (not user data): survives logout on purpose. */
const DISMISSED_KEY = 'hub.device.installNoticeDismissed'

function readDismissed(): boolean {
  try {
    return localStorage.getItem(DISMISSED_KEY) === '1'
  } catch {
    return false
  }
}

/** The panel notice: only for devices that can install and until the person dismisses it. */
export function useInstallNotice() {
  const { state, install } = useInstall()
  const [dismissed, setDismissed] = useState(readDismissed)
  const dismiss = useCallback(() => {
    setDismissed(true)
    try {
      localStorage.setItem(DISMISSED_KEY, '1')
    } catch {
      // storage unavailable: hidden for this visit only
    }
  }, [])
  return { state, install, visible: !dismissed && (state === 'ios' || state === 'prompt'), dismiss }
}
