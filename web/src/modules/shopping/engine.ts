// Offline-first sync engine of one user in one household (ARCHITECTURE §7).
// Every change is written to the local store and to the outbox in the same
// transaction and shows at once; the outbox is sent in order and in batches
// to POST …/sync (idempotent by operation id), on open, when the network or
// the realtime connection comes back and after a failure (growing waits).
// Server answers and realtime events update the server copy ("base"); what
// the screen shows is always the base with the pending operations on top.
import { ClientResponseError } from 'pocketbase'
import { isForbidden, isOffline, isTransient, shoppingErrorMessage, type ShoppingApi, type SyncOp } from './api'
import {
  changedFields,
  isCategory,
  MAX_OPS,
  newItemId,
  newOpId,
  normalizeKey,
  normalizeOrder,
  rebase,
  type Category,
  type Item,
  type ItemFields,
  type Notice,
  type OpKind,
  type OutboxEntry,
  type ShoppingList,
  type Suggestion,
  type SyncResult,
} from './model'
import { deleteStore, isQuotaError, toMemory, type Store } from './store'

export type Snapshot = {
  lists: ShoppingList[]
  items: Item[]
  order: Category[]
  suggestions: Suggestion[]
  notices: Notice[]
  /** Operations not yet confirmed by the server. */
  pending: number
  /** UTC ISO of the last full sync; '' = never (nothing stored yet). */
  syncedAt: string
}

export type EngineStatus = {
  syncing: boolean
  /** Expected problem to show inline (Spanish), or null. */
  error: string | null
  /** 403: no longer a member or module disabled; the local data was deleted. */
  gone: boolean
  /** false: the device cannot store the list (private mode, full): online only. */
  persistent: boolean
  /** Unexpected error, rethrown by the screens to the ErrorBoundary. */
  fatal: unknown
}

export type NewItem = { name: string; list: string; quantity?: number; unit?: string; category?: Category | ''; note?: string }

type Options = {
  userId: string
  householdId: string
  store: Store
  api: ShoppingApi
  /** First retry wait; it doubles on each failure up to maxRetryMs. */
  retryBaseMs?: number
  maxRetryMs?: number
  onGone?: () => void
}

const RETRY_ERROR = 'No se han podido enviar los cambios. Se reintentará automáticamente.'
const REFRESH_ERROR = 'No se ha podido actualizar la lista. Se reintentará automáticamente.'
const SESSION_ERROR = 'Tu sesión ha caducado. Vuelve a entrar para enviar los cambios.'

export class ShoppingEngine {
  readonly userId: string
  readonly householdId: string
  private store: Store
  private api: ShoppingApi
  private retryBaseMs: number
  private maxRetryMs: number
  private onGone?: () => void
  private status: EngineStatus
  private listeners = new Set<() => void>()
  private net: Promise<unknown> = Promise.resolve()
  private flushing: Promise<void> | null = null
  private attempts = 0
  private retryTimer: ReturnType<typeof setTimeout> | null = null
  private unsubscribe: (() => void) | null = null
  private disposed = false

  constructor(o: Options) {
    this.userId = o.userId
    this.householdId = o.householdId
    this.store = o.store
    this.api = o.api
    this.retryBaseMs = o.retryBaseMs ?? 2000
    this.maxRetryMs = o.maxRetryMs ?? 60_000
    this.onGone = o.onGone
    this.status = { syncing: false, error: null, gone: false, persistent: o.store.persistent, fatal: null }
  }

  get isDisposed() {
    return this.disposed
  }

  /** Data or status changed. */
  subscribe = (listener: () => void) => {
    this.listeners.add(listener)
    return () => void this.listeners.delete(listener)
  }

  getStatus = () => this.status

  private emit() {
    for (const l of this.listeners) l()
  }

  private setStatus(patch: Partial<EngineStatus>) {
    this.status = { ...this.status, ...patch }
    this.emit()
  }

  // ---- lifecycle ----------------------------------------------------------

  /** Connects realtime, listens for the network and syncs once. */
  start() {
    window.addEventListener('online', this.onOnline)
    void this.connect()
    if (navigator.onLine) void this.sync()
  }

  dispose() {
    if (this.disposed) return
    this.disposed = true
    this.clearRetry()
    window.removeEventListener('online', this.onOnline)
    this.unsubscribe?.()
    this.unsubscribe = null
    this.store.close()
    this.listeners.clear()
  }

  private onOnline = () => {
    if (!this.unsubscribe) void this.connect()
    void this.sync()
  }

  private async connect() {
    try {
      const unsubscribe = await this.api.subscribe(this.householdId, {
        item: (action, record) => void this.guard(this.applyRemoteItem(action, record)),
        list: (action, record) => void this.guard(this.applyRemoteList(action, record)),
        // Events may have been missed while disconnected: send and reload everything.
        reconnect: () => void this.sync(),
      })
      if (this.disposed) unsubscribe()
      else this.unsubscribe = unsubscribe
    } catch (err) {
      // No connection now: retried on the "online" event.
      if (!(err instanceof ClientResponseError)) this.fail(err)
    }
  }

  /** Unexpected errors reach the screens (ErrorBoundary) unless the engine was closed meanwhile. */
  private fail(err: unknown) {
    if (!this.disposed) this.setStatus({ fatal: err })
  }

  private async guard(p: Promise<unknown>) {
    try {
      await p
    } catch (err) {
      this.fail(err)
    }
  }

  // ---- reading ------------------------------------------------------------

  async snapshot(): Promise<Snapshot> {
    // Closed (logout, another household) or wiped (403): nothing to show any more.
    if (this.disposed || this.status.gone) return emptySnapshot()
    try {
      return await this.read()
    } catch (err) {
      if (this.disposed || this.status.gone) return emptySnapshot()
      throw err
    }
  }

  private async read(): Promise<Snapshot> {
    const s = this.store
    const [lists, items, suggestions, notices, order, synced, pending] = await Promise.all([
      s.lists.toArray(),
      s.items.toArray(),
      s.suggestions.toArray(),
      s.notices.toArray(),
      s.meta.get('order'),
      s.meta.get('syncedAt'),
      s.outbox.count(),
    ])
    return {
      lists,
      items,
      suggestions,
      notices,
      order: normalizeOrder(order?.value),
      syncedAt: typeof synced?.value === 'string' ? synced.value : '',
      pending,
    }
  }

  pendingCount(): Promise<number> {
    return this.store.outbox.count()
  }

  // ---- local changes ------------------------------------------------------

  private entry(kind: OpKind, target: string, baseRev: number, fields: ItemFields, label: string): OutboxEntry {
    return { opId: newOpId(), kind, target, baseRev, fields, label, queuedAt: new Date().toISOString() }
  }

  /** Runs fn on the store; a full disk moves the data to memory (online only) and retries once. */
  private async withStore<R>(fn: (s: Store) => Promise<R>): Promise<R> {
    try {
      return await fn(this.store)
    } catch (err) {
      if (!isQuotaError(err) || !this.store.persistent) throw err
      const old = this.store
      this.store = await toMemory(old)
      old.close()
      this.setStatus({ persistent: false })
      return fn(this.store)
    }
  }

  private async enqueue(entries: OutboxEntry[]) {
    if (this.disposed || this.status.gone) return
    await this.withStore((s) =>
      s.tx(async () => {
        for (const e of entries) await s.outbox.put(e)
        await this.recompute(s, entries.map((e) => e.target))
      }),
    )
    this.emit()
    if (navigator.onLine) void this.flush()
  }

  /** Adds a product (id generated here); without category, the one last used for that name (D2). */
  async addItem(input: NewItem): Promise<string> {
    const id = newItemId()
    let category = input.category ?? ''
    if (!category) {
      const key = normalizeKey(input.name)
      const remembered = (await this.store.suggestions.toArray()).find((s) => s.name_key === key)?.category
      category = isCategory(remembered) ? remembered : ''
    }
    const fields: ItemFields = {
      list: input.list,
      name: input.name.trim(),
      quantity: input.quantity ?? 0,
      unit: input.unit?.trim() ?? '',
      category,
      note: input.note?.trim() ?? '',
    }
    await this.enqueue([this.entry('create', id, 0, fields, fields.name!)])
    return id
  }

  /** Changes some fields; nothing is queued when nothing changes. */
  async updateItem(id: string, fields: ItemFields) {
    const item = await this.store.items.get(id)
    if (!item) return
    const changed = changedFields(item, fields)
    if (!Object.keys(changed).length) return
    await this.enqueue([this.entry('update', id, item.rev, changed, item.name)])
  }

  async toggleChecked(id: string) {
    const item = await this.store.items.get(id)
    if (item) await this.updateItem(id, { checked: !item.checked })
  }

  async deleteItem(id: string) {
    const item = await this.store.items.get(id)
    if (item) await this.enqueue([this.entry('delete', id, item.rev, {}, item.name)])
  }

  /**
   * "Vaciar marcados" of one list only. Online with nothing queued it uses the
   * server route (one activity entry, D5); otherwise each checked product is
   * queued as a delete, so it also works without network. Returns how many.
   */
  async clearChecked(listId: string): Promise<number> {
    const checked = (await this.store.items.toArray()).filter((i) => i.list === listId && i.checked)
    if (!checked.length) return 0
    if (navigator.onLine && (await this.store.outbox.count()) === 0) {
      try {
        await this.api.clearChecked(this.householdId, listId)
        await this.withStore((s) =>
          s.tx(async () => {
            const gone = (await s.base.toArray()).filter((b) => b.list === listId && b.checked).map((b) => b.id)
            await s.base.bulkDelete(gone)
            await this.recompute(s, [...gone, ...checked.map((i) => i.id)])
          }),
        )
        this.emit()
        return checked.length
      } catch (err) {
        if (isForbidden(err)) {
          await this.wipe()
          return 0
        }
        if (!isTransient(err)) throw err
      }
    }
    await this.enqueue(checked.map((i) => this.entry('delete', i.id, i.rev, {}, i.name)))
    return checked.length
  }

  async dismissNotice(id: number) {
    await this.store.notices.delete(id)
    this.emit()
  }

  /** What the screen shows for each id: server copy plus pending operations. */
  private async recompute(s: Store, ids: Iterable<string>) {
    const queue = await s.outbox.toArray()
    for (const id of new Set(ids)) {
      const view = rebase((await s.base.get(id)) ?? null, queue.filter((e) => e.target === id), this.userId, this.householdId)
      if (view) await s.items.put(view)
      else await s.items.delete(id)
    }
  }

  /** Stores a server copy unless a newer one is already there (late realtime event). */
  private async putBase(s: Store, record: Item) {
    if (record.household && record.household !== this.householdId) return
    const current = await s.base.get(record.id)
    if (!current || record.rev >= current.rev) await s.base.put(record)
  }

  // ---- server -------------------------------------------------------------

  private serial<T>(task: () => Promise<T>): Promise<T> {
    const run = this.net.then(task, task)
    this.net = run.catch(() => undefined)
    return run
  }

  /** Sends the outbox (one run at a time); a full re-sync follows when it empties. */
  flush(): Promise<void> {
    if (this.flushing) return this.flushing
    const run: Promise<void> = this.serial(async () => {
      for (;;) {
        const { sent, done } = await this.sendQueue()
        if (!sent || !done) return
        await this.refresh()
        // A change made while reloading joined this run (flush returned it): send it too.
        if (this.disposed || this.status.gone || !(await this.store.outbox.count())) return
      }
    }).finally(() => {
      if (this.flushing === run) this.flushing = null
    })
    this.flushing = run
    return run
  }

  /** Sends the outbox and then reloads everything from the server. */
  sync(): Promise<void> {
    return this.serial(async () => {
      const { done } = await this.sendQueue()
      if (done) await this.refresh()
    })
  }

  /** done = the queue is empty; sent = at least one batch was answered. */
  private async sendQueue(): Promise<{ sent: boolean; done: boolean }> {
    let sent = false
    if (this.disposed || this.status.gone) return { sent, done: false }
    this.setStatus({ syncing: true })
    try {
      for (;;) {
        if (this.disposed) return { sent, done: false }
        const batch = (await this.store.outbox.toArray()).slice(0, MAX_OPS)
        if (!batch.length) return { sent, done: true }
        let results: SyncResult[]
        try {
          results = await this.api.sync(this.householdId, batch.map(toSyncOp))
        } catch (err) {
          if (this.disposed) return { sent, done: false }
          if (await this.sendFailed(err, batch)) continue
          return { sent, done: false }
        }
        if (this.disposed) return { sent, done: false }
        await this.withStore((s) => s.tx(() => this.settle(s, batch, results)))
        sent = true
        this.attempts = 0
        this.clearRetry()
        this.setStatus({ error: null })
      }
    } catch (err) {
      this.fail(err)
      return { sent, done: false }
    } finally {
      if (!this.disposed) this.setStatus({ syncing: false })
    }
  }

  /** Handles a failed request; true when the batch left the queue (permanent refusal). */
  private async sendFailed(err: unknown, batch: OutboxEntry[]): Promise<boolean> {
    if (!(err instanceof ClientResponseError)) throw err
    if (err.status === 403) {
      await this.wipe()
      return false
    }
    if (err.status === 401) {
      this.setStatus({ error: SESSION_ERROR })
      return false
    }
    if (isTransient(err)) {
      this.scheduleRetry()
      this.setStatus({ error: isOffline(err) && !navigator.onLine ? null : RETRY_ERROR })
      return false
    }
    // Any other 4xx refuses the whole request: it would never pass; never lost silently.
    const reason = shoppingErrorMessage(err, { hub: true }) ?? 'El servidor no ha aceptado el cambio.'
    await this.withStore((s) =>
      s.tx(async () => {
        await s.outbox.bulkDelete(batch.map((e) => e.seq!))
        for (const e of batch) await s.notices.put({ kind: 'rejected', label: e.label, reason, by: '' })
        await this.recompute(s, batch.map((e) => e.target))
      }),
    )
    this.emit()
    return true
  }

  /** Applies one batch answer: confirmed and refused operations leave the queue. */
  private async settle(s: Store, batch: OutboxEntry[], results: SyncResult[]) {
    const byOp = new Map(results.map((r) => [r.opId, r]))
    const touched = new Set<string>()
    const dropTargets = new Set<string>()
    for (const e of batch) {
      const res = byOp.get(e.opId)
      if (!res) continue // not answered: stays queued and is resent
      await s.outbox.delete(e.seq!)
      touched.add(e.target)
      if (res.record) await this.putBase(s, res.record)
      else if (res.deleted) await s.base.delete(e.target)
      if (res.status !== 'rejected') continue
      const goneForGood = res.deleted || (e.kind === 'create' && !res.record)
      if (!dropTargets.has(e.target)) await this.notice(s, e, res)
      // Later operations on a product that does not exist would only be refused again.
      if (goneForGood) dropTargets.add(e.target)
    }
    if (dropTargets.size) {
      const sent = new Set(batch.map((e) => e.seq))
      const rest = (await s.outbox.toArray()).filter((e) => dropTargets.has(e.target) && !sent.has(e.seq))
      await s.outbox.bulkDelete(rest.map((e) => e.seq!))
    }
    await this.recompute(s, touched)
  }

  private async notice(s: Store, e: OutboxEntry, res: SyncResult) {
    if (res.deleted) {
      // Deleted by me elsewhere, or we both wanted it gone: nothing to tell.
      if (e.kind === 'delete' || (res.deletedBy && res.deletedBy === this.userId)) return
      await s.notices.put({ kind: 'deleted', label: e.label, reason: res.reason ?? '', by: res.deletedBy ?? '' })
      return
    }
    await s.notices.put({ kind: 'rejected', label: e.label, reason: res.reason || 'El servidor no ha aceptado el cambio.', by: '' })
  }

  /** Full reload from the server; pending local operations stay on top. */
  private async refresh() {
    if (this.disposed || this.status.gone) return
    this.setStatus({ syncing: true })
    try {
      let state
      try {
        state = await this.api.fetchAll(this.householdId)
      } catch (err) {
        if (this.disposed) return
        if (!(err instanceof ClientResponseError)) throw err
        if (isForbidden(err)) return void (await this.wipe())
        if (isTransient(err)) {
          this.scheduleRetry()
          this.setStatus({ error: isOffline(err) && !navigator.onLine ? null : REFRESH_ERROR })
          return
        }
        this.setStatus({ error: shoppingErrorMessage(err) })
        return
      }
      if (this.disposed) return
      await this.withStore((s) =>
        s.tx(async () => {
          await s.lists.clear()
          await s.lists.bulkPut(state.lists)
          await s.suggestions.clear()
          await s.suggestions.bulkPut(state.suggestions)
          const serverIds = new Set(state.items.map((i) => i.id))
          const stale = (await s.base.toArray()).filter((b) => !serverIds.has(b.id)).map((b) => b.id)
          await s.base.bulkDelete(stale)
          for (const item of state.items) await this.putBase(s, item)
          const ids = [...serverIds, ...stale, ...(await s.items.toArray()).map((i) => i.id), ...(await s.outbox.toArray()).map((e) => e.target)]
          await this.recompute(s, ids)
          await s.meta.put({ key: 'order', value: state.order })
          await s.meta.put({ key: 'syncedAt', value: new Date().toISOString() })
        }),
      )
      this.attempts = 0
      this.clearRetry()
      this.setStatus({ error: null })
    } catch (err) {
      this.fail(err)
    } finally {
      if (!this.disposed) this.setStatus({ syncing: false })
    }
  }

  private scheduleRetry() {
    this.attempts++
    const wait = Math.min(this.maxRetryMs, this.retryBaseMs * 2 ** (this.attempts - 1))
    this.clearRetry()
    this.retryTimer = setTimeout(() => {
      this.retryTimer = null
      void this.sync()
    }, wait)
  }

  private clearRetry() {
    if (this.retryTimer) clearTimeout(this.retryTimer)
    this.retryTimer = null
  }

  /** 403: expelled or module disabled. The household's local data is deleted. */
  private async wipe() {
    if (this.status.gone) return
    this.clearRetry()
    this.unsubscribe?.()
    this.unsubscribe = null
    this.store.close()
    this.setStatus({ gone: true, syncing: false, error: null })
    this.onGone?.()
    try {
      await deleteStore(this.userId, this.householdId)
    } catch (err) {
      this.fail(err)
    }
  }

  // ---- realtime -----------------------------------------------------------

  async applyRemoteItem(action: string, record: Item) {
    if (this.disposed || this.status.gone || record.household !== this.householdId) return
    await this.withStore((s) =>
      s.tx(async () => {
        if (action === 'delete') await s.base.delete(record.id)
        else await this.putBase(s, record)
        await this.recompute(s, [record.id])
      }),
    )
    this.emit()
  }

  async applyRemoteList(action: string, list: ShoppingList) {
    if (this.disposed || this.status.gone || list.household !== this.householdId) return
    await this.withStore((s) =>
      s.tx(async () => {
        if (action !== 'delete') return void (await s.lists.put(list))
        await s.lists.delete(list.id)
        // Its products go with it (cascade on the server).
        const gone = (await s.base.toArray()).filter((b) => b.list === list.id).map((b) => b.id)
        await s.base.bulkDelete(gone)
        await this.recompute(s, [...gone, ...(await s.items.toArray()).filter((i) => i.list === list.id).map((i) => i.id)])
      }),
    )
    this.emit()
  }
}

function emptySnapshot(): Snapshot {
  return { lists: [], items: [], order: normalizeOrder(null), suggestions: [], notices: [], pending: 0, syncedAt: '' }
}

function toSyncOp(e: OutboxEntry): SyncOp {
  const op: SyncOp = { opId: e.opId, type: e.kind, id: e.target, baseRev: e.baseRev }
  if (e.kind !== 'delete') op.fields = e.fields
  return op
}
