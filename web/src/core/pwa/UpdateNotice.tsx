import { useRegisterSW } from 'virtual:pwa-register/react'
import { Button } from '../../ui/Button'

/** How often an open app asks the server for a new version. */
const CHECK_EVERY_MS = 60 * 60 * 1000

/** The single hourly check: a new registration (or a remounted root) replaces it, never piles up. */
let checkTimer: ReturnType<typeof setInterval> | undefined

/**
 * Registers the service worker (app shell only, see pwa.config.ts) and, when
 * a new version is waiting, asks before switching: never a silent reload in
 * the middle of what the person is doing.
 */
export function UpdateNotice() {
  const {
    needRefresh: [needRefresh],
    updateServiceWorker,
  } = useRegisterSW({
    onRegisteredSW(_url, registration) {
      if (!registration) return
      clearInterval(checkTimer)
      checkTimer = setInterval(() => {
        if (navigator.onLine) void registration.update()
      }, CHECK_EVERY_MS)
    },
  })

  if (!needRefresh) return null
  return (
    <div className="fixed inset-x-0 bottom-[calc(5rem+env(safe-area-inset-bottom))] z-30 mx-auto max-w-md px-4">
      <div role="status" className="flex items-center gap-3 rounded-2xl bg-slate-900 p-3 pl-4 text-white shadow-lg">
        <p className="flex-1 font-medium">Hay una versión nueva</p>
        <Button onClick={() => void updateServiceWorker(true)}>Actualizar</Button>
      </div>
    </div>
  )
}
