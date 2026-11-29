// One sync engine per user and household while some screen uses it. A
// session change (logout, another user) closes the engines of the previous
// user at once, so nothing keeps writing their data on this device.
import { pb } from '../../lib/pb'
import { serverApi, type ShoppingApi } from './api'
import { ShoppingEngine } from './engine'
import { countStoredPending, deleteUserStores, openStore, storeName } from './store'

/** Keeps the engine (realtime, store) alive briefly between screens, e.g. panel → list. */
const GRACE_MS = 3000

type Entry = { engine: ShoppingEngine; refs: number; timer: ReturnType<typeof setTimeout> | null }

const live = new Map<string, Promise<Entry>>()
/** The opened ones, to close them synchronously on a session change. */
const opened = new Map<string, Entry>()
let api: ShoppingApi = serverApi

/** Tests: use a fake server. */
export function setShoppingApi(next: ShoppingApi) {
  api = next
}

export async function acquireEngine(userId: string, householdId: string): Promise<ShoppingEngine> {
  const key = storeName(userId, householdId)
  let entry = live.get(key)
  if (!entry) {
    entry = (async () => {
      const store = await openStore(userId, householdId)
      const engine = new ShoppingEngine({ userId, householdId, store, api, onGone: () => {
        live.delete(key)
        opened.delete(key)
      } })
      // The session changed while opening: never start for someone else.
      if (pb.authStore.record?.id !== userId) {
        engine.dispose()
        throw new Error('La sesión ha cambiado')
      }
      engine.start()
      const e: Entry = { engine, refs: 0, timer: null }
      opened.set(key, e)
      return e
    })()
    live.set(key, entry)
    entry.catch(() => live.get(key) === entry && live.delete(key))
  }
  const e = await entry
  if (e.timer) clearTimeout(e.timer)
  e.timer = null
  e.refs++
  return e.engine
}

export function releaseEngine(engine: ShoppingEngine) {
  const key = storeName(engine.userId, engine.householdId)
  const entry = live.get(key)
  if (!entry) return
  void entry.then((e) => {
    if (e.engine !== engine) return
    e.refs--
    if (e.refs > 0) return
    if (e.timer) clearTimeout(e.timer)
    e.timer = setTimeout(() => {
      if (e.refs > 0) return
      e.engine.dispose()
      if (live.get(key) === entry) live.delete(key)
      if (opened.get(key) === e) opened.delete(key)
    }, GRACE_MS)
  })
}

/** Closes every engine (and its database connection) not of `keepUserId`, synchronously. */
export function closeEngines(keepUserId = '') {
  for (const [key, e] of [...opened]) {
    if (e.engine.userId === keepUserId) continue
    if (e.timer) clearTimeout(e.timer)
    e.engine.dispose()
    opened.delete(key)
    live.delete(key)
  }
}

/**
 * Unsent shopping changes of the user on this device, in every household
 * (D10: warn before logging out). Counts open engines (also in-memory ones)
 * and the stored databases of the user.
 */
export async function pendingChanges(userId: string): Promise<number> {
  if (!userId) return 0
  let total = 0
  const skip = new Set<string>()
  for (const [key, e] of opened) {
    if (e.engine.isDisposed || e.engine.userId !== userId) continue
    total += await e.engine.pendingCount()
    skip.add(key)
  }
  return total + (await countStoredPending(userId, skip))
}

const sessionUser = () => (pb.authStore.isValid ? (pb.authStore.record?.id ?? '') : '')
let lastUserId = sessionUser()

// Logout or another user: the previous user's engines stop, then their
// databases are deleted (also where the core cannot list them).
pb.authStore.onChange(() => {
  const current = sessionUser()
  closeEngines(current)
  const previous = lastUserId
  lastUserId = current
  if (previous && previous !== current) {
    // Best effort, like the core logout (Promise.allSettled): a failure here
    // must not block logging out, and the core wipe runs as well.
    void deleteUserStores(previous).catch(() => undefined)
  }
})
