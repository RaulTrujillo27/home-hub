import { useSyncExternalStore } from 'react'
import { ClientResponseError, type RecordModel } from 'pocketbase'
import { pb } from '../../lib/pb'
import { queryClient } from '../../lib/queryClient'
import { forgetPushDevice } from '../push/device'

/** Cache Storage entries that hold only the app shell (no user data). */
const SHELL_CACHE_PREFIX = 'workbox-precache'
/** Public pages that make no sense as a post-login destination. */
const PUBLIC_PATHS = ['/login', '/join', '/access']

/**
 * Returns `target` only when it is an internal path of this app (never another
 * origin, protocol-relative URL or public auth page); otherwise "/".
 */
export function safeRedirect(target: unknown): string {
  if (typeof target !== 'string' || !target.startsWith('/') || target.startsWith('//') || target.includes('\\')) {
    return '/'
  }
  try {
    const url = new URL(target, window.location.origin)
    // Dot segments can normalize into "//host": re-check after normalizing.
    if (url.origin !== window.location.origin || url.pathname.startsWith('//') || PUBLIC_PATHS.includes(url.pathname)) {
      return '/'
    }
    return url.pathname + url.search + url.hash
  } catch {
    return '/'
  }
}

let captured: { path: string; secret: string } | null = null

/**
 * Reads a secret passed in the URL fragment (`/join#<code>`, `/access#<token>`),
 * removes it from the address bar and history at once, and keeps it in memory
 * only (never in storage, the route or logs) so a remount can still use it.
 */
export function takeHashSecret(): string {
  const { hash, pathname, search } = window.location
  const raw = hash.replace(/^#/, '')
  if (raw) {
    window.history.replaceState(window.history.state, '', pathname + search)
    let secret = raw
    try {
      secret = decodeURIComponent(raw)
    } catch {
      // keep the raw value; the server will reject it if malformed
    }
    captured = { path: pathname, secret: secret.trim() }
  }
  return captured?.path === pathname ? captured.secret : ''
}

export function forgetHashSecret() {
  captured = null
}

async function clearIndexedDb() {
  if (typeof indexedDB === 'undefined' || !indexedDB || typeof indexedDB.databases !== 'function') return
  const dbs = await indexedDB.databases()
  await Promise.allSettled(
    dbs.map(
      ({ name }) =>
        new Promise<void>((resolve, reject) => {
          if (!name) return resolve()
          const req = indexedDB.deleteDatabase(name)
          req.onsuccess = () => resolve()
          req.onerror = () => reject(req.error)
          req.onblocked = () => resolve()
        }),
    ),
  )
}

async function clearCaches() {
  if (typeof caches === 'undefined' || !caches) return
  const keys = await caches.keys()
  await Promise.allSettled(keys.filter((k) => !k.startsWith(SHELL_CACHE_PREFIX)).map((k) => caches.delete(k)))
}

/** App keys in localStorage: 'hub.device.*' are device preferences and survive logout. */
const APP_KEY_PREFIX = 'hub.'
const DEVICE_KEY_PREFIX = 'hub.device.'

/** Drops what the session left in localStorage (e.g. the last household id). */
function clearSessionStorage() {
  try {
    const keys = Object.keys(localStorage).filter((k) => k.startsWith(APP_KEY_PREFIX) && !k.startsWith(DEVICE_KEY_PREFIX))
    for (const k of keys) localStorage.removeItem(k)
  } catch {
    // storage unavailable: nothing was saved there
  }
}

/**
 * Central logout: first, while the session is still there, the server forgets
 * this device's push subscription (bounded wait) and the browser drops it;
 * then the token and every trace of user data on this device go (query
 * cache, app keys in localStorage, IndexedDB/Dexie, service-worker data
 * caches). Tolerates any of those steps being absent or failing.
 */
export async function logout(): Promise<void> {
  await forgetPushDevice()
  pb.authStore.clear()
  queryClient.clear()
  clearSessionStorage()
  await Promise.allSettled([clearIndexedDb(), clearCaches()])
}

/** Saves a new session, wiping the previous user's local data first if it was someone else. */
export async function startSession(token: string, record: RecordModel) {
  if (pb.authStore.record && pb.authStore.record.id !== record.id) await logout()
  pb.authStore.save(token, record)
}

/**
 * On app open: renews the token. A token the server rejects (expired, revoked,
 * user deleted) ends the session; a network failure keeps it (offline use).
 */
export async function refreshSession(): Promise<void> {
  if (!pb.authStore.isValid) return
  try {
    await pb.collection('users').authRefresh({ requestKey: null })
  } catch (err) {
    if (!(err instanceof ClientResponseError)) throw err
    // 4xx = the server rejected this token; 0/429/5xx = try again next time.
    if (err.status >= 400 && err.status < 500 && err.status !== 429) await logout()
  }
}

function subscribe(cb: () => void) {
  return pb.authStore.onChange(cb)
}

/** Current session, re-rendering on login/logout/refresh. */
export function useSession(): RecordModel | null {
  const token = useSyncExternalStore(subscribe, () => pb.authStore.token)
  return token && pb.authStore.isValid ? pb.authStore.record : null
}
