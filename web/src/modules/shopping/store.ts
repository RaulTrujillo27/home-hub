// Local storage of the shopping list on this device: one IndexedDB (Dexie)
// database per user and household, so households and users never mix. When
// IndexedDB is not usable (private mode, no space), an in-memory store with
// the same shape keeps the list working while online.
import Dexie, { type EntityTable } from 'dexie'
import type { Item, Notice, OutboxEntry, ShoppingList, Suggestion } from './model'

export type Meta = { key: string; value: unknown }

/** The table operations the sync engine uses (a subset of Dexie's Table). */
export interface Table<T, K> {
  get(key: K): Promise<T | undefined>
  put(value: T): Promise<unknown>
  bulkPut(values: T[]): Promise<unknown>
  delete(key: K): Promise<void>
  bulkDelete(keys: K[]): Promise<void>
  /** In primary-key order (the outbox: queue order). */
  toArray(): Promise<T[]>
  clear(): Promise<void>
  count(): Promise<number>
}

export interface Store {
  /** false: in memory only (changes are lost on reload). */
  readonly persistent: boolean
  lists: Table<ShoppingList, string>
  /** What the screen shows: server state with pending operations on top. */
  items: Table<Item, string>
  /** Last server state of each item. */
  base: Table<Item, string>
  outbox: Table<OutboxEntry, number>
  suggestions: Table<Suggestion, string>
  notices: Table<Notice, number>
  meta: Table<Meta, string>
  /** Runs fn atomically (all of its writes or none); transactions never interleave. */
  tx<R>(fn: () => Promise<R>): Promise<R>
  close(): void
}

const DB_PREFIX = 'hub-shopping'

/** Database of one user in one household (ids are [a-z0-9]{15}). */
export const storeName = (userId: string, householdId: string) => `${DB_PREFIX}-${userId}-${householdId}`
const userPrefix = (userId: string) => `${DB_PREFIX}-${userId}-`

class ShoppingDexie extends Dexie {
  lists!: EntityTable<ShoppingList, 'id'>
  items!: EntityTable<Item, 'id'>
  base!: EntityTable<Item, 'id'>
  outbox!: EntityTable<OutboxEntry, 'seq'>
  suggestions!: EntityTable<Suggestion, 'id'>
  notices!: EntityTable<Notice, 'id'>
  meta!: EntityTable<Meta, 'key'>

  constructor(name: string) {
    super(name)
    this.version(1).stores({
      lists: 'id',
      items: 'id',
      base: 'id',
      outbox: '++seq',
      suggestions: 'id',
      notices: '++id',
      meta: 'key',
    })
  }
}

class DexieStore implements Store {
  readonly persistent = true
  constructor(private db: ShoppingDexie) {}
  get lists() { return this.db.lists as unknown as Table<ShoppingList, string> }
  get items() { return this.db.items as unknown as Table<Item, string> }
  get base() { return this.db.base as unknown as Table<Item, string> }
  get outbox() { return this.db.outbox as unknown as Table<OutboxEntry, number> }
  get suggestions() { return this.db.suggestions as unknown as Table<Suggestion, string> }
  get notices() { return this.db.notices as unknown as Table<Notice, number> }
  get meta() { return this.db.meta as unknown as Table<Meta, string> }
  tx<R>(fn: () => Promise<R>): Promise<R> {
    const db = this.db
    return db.transaction('rw', [db.lists, db.items, db.base, db.outbox, db.suggestions, db.notices, db.meta], fn)
  }
  close() {
    this.db.close()
  }
}

class MemoryTable<T extends object, K extends string | number> implements Table<T, K> {
  private rows = new Map<K, T>()
  private next = 1
  constructor(private key: keyof T, private autoIncrement = false) {}
  async get(key: K) {
    const row = this.rows.get(key)
    return row && structuredClone(row)
  }
  async put(value: T) {
    let row = structuredClone(value)
    if (this.autoIncrement && row[this.key] === undefined) row = { ...row, [this.key]: this.next++ }
    const key = row[this.key] as K
    if (typeof key === 'number') this.next = Math.max(this.next, key + 1)
    this.rows.set(key, row)
    return key
  }
  async bulkPut(values: T[]) {
    for (const v of values) await this.put(v)
  }
  async delete(key: K) {
    this.rows.delete(key)
  }
  async bulkDelete(keys: K[]) {
    for (const k of keys) this.rows.delete(k)
  }
  async toArray() {
    return [...this.rows.entries()]
      .sort(([a], [b]) => (a < b ? -1 : a > b ? 1 : 0))
      .map(([, row]) => structuredClone(row))
  }
  async clear() {
    this.rows.clear()
  }
  async count() {
    return this.rows.size
  }
}

export class MemoryStore implements Store {
  readonly persistent = false
  lists = new MemoryTable<ShoppingList, string>('id')
  items = new MemoryTable<Item, string>('id')
  base = new MemoryTable<Item, string>('id')
  outbox = new MemoryTable<OutboxEntry, number>('seq', true)
  suggestions = new MemoryTable<Suggestion, string>('id')
  notices = new MemoryTable<Notice, number>('id', true)
  meta = new MemoryTable<Meta, string>('key')
  private chain: Promise<unknown> = Promise.resolve()
  tx<R>(fn: () => Promise<R>): Promise<R> {
    // No rollback in memory: writes are cheap and do not fail.
    const run = this.chain.then(fn, fn)
    this.chain = run.catch(() => undefined)
    return run
  }
  close() {}
}

/** Copies everything of `from` into a new memory store (fallback when the disk is full). */
export async function toMemory(from: Store): Promise<MemoryStore> {
  const to = new MemoryStore()
  await to.lists.bulkPut(await from.lists.toArray())
  await to.items.bulkPut(await from.items.toArray())
  await to.base.bulkPut(await from.base.toArray())
  await to.outbox.bulkPut(await from.outbox.toArray())
  await to.suggestions.bulkPut(await from.suggestions.toArray())
  await to.notices.bulkPut(await from.notices.toArray())
  await to.meta.bulkPut(await from.meta.toArray())
  return to
}

/** Opens the user's database for the household; memory when IndexedDB is unusable. */
export async function openStore(userId: string, householdId: string): Promise<Store> {
  if (typeof indexedDB === 'undefined' || !indexedDB) return new MemoryStore()
  const db = new ShoppingDexie(storeName(userId, householdId))
  try {
    await db.open()
    return new DexieStore(db)
  } catch {
    db.close()
    return new MemoryStore()
  }
}

/** Deletes the user's database of one household (expelled, module disabled). */
export async function deleteStore(userId: string, householdId: string): Promise<void> {
  if (typeof indexedDB === 'undefined' || !indexedDB) return
  await Dexie.delete(storeName(userId, householdId))
}

/**
 * Deletes every database of the user on this device. Dexie lists them even
 * where indexedDB.databases() is missing (Firefox < 126, some WebViews), in
 * which case the core logout cannot find them.
 */
export async function deleteUserStores(userId: string): Promise<void> {
  if (typeof indexedDB === 'undefined' || !indexedDB) return
  const names = (await Dexie.getDatabaseNames()).filter((n) => n.startsWith(userPrefix(userId)))
  await Promise.all(names.map((n) => Dexie.delete(n)))
}

/** Unsent operations in the user's databases on this device, except the ones in `skip`. */
export async function countStoredPending(userId: string, skip: Set<string>): Promise<number> {
  if (typeof indexedDB === 'undefined' || !indexedDB) return 0
  const names = (await Dexie.getDatabaseNames()).filter((n) => n.startsWith(userPrefix(userId)) && !skip.has(n))
  let total = 0
  for (const name of names) {
    const db = new ShoppingDexie(name)
    try {
      total += await db.outbox.count()
    } finally {
      db.close()
    }
  }
  return total
}

/** QuotaExceededError (also when Dexie wraps it). */
export function isQuotaError(err: unknown): boolean {
  const e = err as { name?: string; inner?: { name?: string } } | null
  return e?.name === 'QuotaExceededError' || e?.inner?.name === 'QuotaExceededError'
}
