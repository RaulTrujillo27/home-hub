// Test-only fake of the shopping server (ARCHITECTURE §7.1 semantics:
// idempotent operation ids, check wins over an unseen uncheck, delete wins).
// Imported by tests only; never by the app.
import { ClientResponseError } from 'pocketbase'
import type { RealtimeHandlers, ServerState, ShoppingApi, SyncOp } from './api'
import { DEFAULT_ORDER, type Category, type Item, type ShoppingList, type Suggestion, type SyncResult } from './model'

export const SUPER_ID = 'listsuper000001'
export const OTHER_LIST_ID = 'listother000001'

export const offlineError = () => new ClientResponseError({ status: 0, response: {} })
export const httpError = (status: number, message = '') => new ClientResponseError({ status, response: { status, message, data: {} } })

export function list(id: string, name: string, extra: Partial<ShoppingList> = {}): ShoppingList {
  return { id, household: 'h1', name, is_default: false, position: 1, created: '2026-11-28 09:00:00.000Z', updated: '2026-11-28 09:00:00.000Z', ...extra }
}

let seq = 0
export function serverItem(name: string, extra: Partial<Item> = {}): Item {
  seq++
  return {
    id: `item${String(seq).padStart(11, '0')}`,
    household: 'h1',
    list: SUPER_ID,
    name,
    quantity: 0,
    unit: '',
    category: '',
    note: '',
    added_by: 'u2',
    checked: false,
    checked_by: '',
    checked_at: '',
    source: 'manual',
    rev: 1,
    created: `2026-11-28 10:00:${String(seq % 60).padStart(2, '0')}.000Z`,
    updated: '2026-11-28 10:00:00.000Z',
    ...extra,
  }
}

type Versions = Record<string, number>

export class FakeShoppingServer implements ShoppingApi {
  lists: ShoppingList[] = [list(SUPER_ID, 'Súper', { is_default: true, position: 0 })]
  items = new Map<string, Item>()
  versions = new Map<string, Versions>()
  order: Category[] = DEFAULT_ORDER
  suggestions: Suggestion[] = []
  applied = new Set<string>()
  tombstones = new Map<string, string>()
  /** Every sync request, in order. */
  calls: SyncOp[][] = []
  clearCalls: string[] = []
  fetchCount = 0
  /** Thrown by the next sync requests, one each. */
  failNext: unknown[] = []
  /** Applies the next batch and then fails as if the answer was lost. */
  loseNextResponse = false
  fetchError: unknown = null
  /** Pending fetches never resolve while set. */
  hangFetch = false
  handlers: RealtimeHandlers | undefined
  /** Custom refusal for an operation (a Spanish reason), else accepted. */
  refuse: ((op: SyncOp) => string | null) | null = null

  constructor(public actor = 'u1') {}

  seed(...items: Item[]) {
    for (const i of items) {
      this.items.set(i.id, structuredClone(i))
      this.versions.set(i.id, {})
    }
    return this
  }

  async sync(_householdId: string, ops: SyncOp[]): Promise<SyncResult[]> {
    this.calls.push(structuredClone(ops))
    const failure = this.failNext.shift()
    if (failure) throw failure
    const results = ops.map((op) => this.apply(op))
    if (this.loseNextResponse) {
      this.loseNextResponse = false
      throw offlineError()
    }
    return structuredClone(results)
  }

  private state(id: string, res: SyncResult): SyncResult {
    const record = this.items.get(id)
    return record ? { ...res, record: structuredClone(record) } : { ...res, record: null, deleted: true, deletedBy: this.tombstones.get(id) }
  }

  private apply(op: SyncOp): SyncResult {
    if (this.applied.has(op.opId)) return this.state(op.id, { opId: op.opId, status: 'already_applied', record: null })
    const reason = this.refuse?.(op)
    if (reason) return { opId: op.opId, status: 'rejected', reason, record: this.items.get(op.id) ?? null }
    const existing = this.items.get(op.id)
    if (op.type === 'create') {
      if (existing) return { opId: op.opId, status: 'already_applied', record: structuredClone(existing) }
      if (this.tombstones.has(op.id)) return { opId: op.opId, status: 'rejected', reason: 'Otra persona borró este producto.', deleted: true, deletedBy: this.tombstones.get(op.id), record: null }
      const f = op.fields ?? {}
      const item: Item = {
        ...serverItem(f.name ?? ''),
        id: op.id,
        list: f.list || SUPER_ID,
        quantity: f.quantity ?? 0,
        unit: f.unit ?? '',
        category: f.category ?? '',
        note: f.note ?? '',
        added_by: this.actor,
        created: new Date().toISOString(),
      }
      this.items.set(op.id, item)
      this.versions.set(op.id, {})
    } else if (op.type === 'update') {
      if (!existing) {
        const by = this.tombstones.get(op.id)
        return { opId: op.opId, status: 'rejected', reason: by ? 'Otra persona borró este producto.' : 'Este producto ya no existe.', deleted: true, deletedBy: by, record: null }
      }
      const v = this.versions.get(op.id)!
      const rev = existing.rev + 1
      const ignored: string[] = []
      let changed = false
      for (const [k, value] of Object.entries(op.fields ?? {})) {
        if (k === 'checked' && value === false && existing.checked && (v.checked ?? 0) > op.baseRev) {
          ignored.push('checked')
          continue
        }
        if ((existing as Record<string, unknown>)[k] === value) continue
        Object.assign(existing, { [k]: value })
        if (k === 'checked') Object.assign(existing, value ? { checked_by: this.actor, checked_at: new Date().toISOString() } : { checked_by: '', checked_at: '' })
        v[k] = rev
        changed = true
      }
      if (changed) existing.rev = rev
      this.applied.add(op.opId)
      return { opId: op.opId, status: 'applied', ignored: ignored.length ? ignored : undefined, record: structuredClone(existing) }
    } else {
      this.items.delete(op.id)
      this.tombstones.set(op.id, this.actor)
      this.applied.add(op.opId)
      return { opId: op.opId, status: 'applied', deleted: true, record: null }
    }
    this.applied.add(op.opId)
    return { opId: op.opId, status: 'applied', record: structuredClone(this.items.get(op.id)!) }
  }

  async clearChecked(_householdId: string, listId: string) {
    this.clearCalls.push(listId)
    let n = 0
    for (const [id, i] of this.items) {
      if (i.list === listId && i.checked) {
        this.items.delete(id)
        n++
      }
    }
    return n
  }

  async fetchAll(): Promise<ServerState> {
    this.fetchCount++
    if (this.hangFetch) return new Promise(() => {})
    if (this.fetchError) throw this.fetchError
    return structuredClone({ lists: this.lists, items: [...this.items.values()], order: this.order, suggestions: this.suggestions })
  }

  async subscribe(_householdId: string, handlers: RealtimeHandlers) {
    this.handlers = handlers
    return () => {
      if (this.handlers === handlers) this.handlers = undefined
    }
  }

  /** Another member changes an item: the server state and a realtime event. */
  remote(action: 'create' | 'update' | 'delete', item: Item, by = 'u2') {
    if (action === 'delete') {
      this.items.delete(item.id)
      this.tombstones.set(item.id, by)
    } else {
      this.items.set(item.id, structuredClone(item))
      if (!this.versions.has(item.id)) this.versions.set(item.id, {})
    }
    this.handlers?.item(action, structuredClone(item))
  }
}
