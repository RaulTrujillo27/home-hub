// Read-only offline copy of the calendar (spec #131 §9). One IndexedDB
// (Dexie) database per user and household keeps the /occurrences answers
// already seen (by range) and the details opened, pruned to today ± 3 months.
// With network the server is shown and the copy refreshed; when a request
// fails for lack of network, the copy is shown with its age. No outbox: the
// calendar never changes without network. A 403 deletes the household's copy
// and a session change the previous user's (the core logout wipes IndexedDB
// too, but cannot list databases where indexedDB.databases() is missing).
import { useSyncExternalStore } from 'react'
import Dexie, { type EntityTable } from 'dexie'
import { ClientResponseError } from 'pocketbase'
import { pb } from '../../lib/pb'
import type { OccurrenceList } from './api'
import { addDays } from './days'

const DB_PREFIX = 'hub-calendar'
/** Days kept around the household's today ("± 3 months"). */
export const KEEP_DAYS = 92

/** Database of one user in one household (ids are [a-z0-9]{15}). */
export const calendarDbName = (userId: string, householdId: string) => `${DB_PREFIX}-${userId}-${householdId}`
const userPrefix = (userId: string) => `${DB_PREFIX}-${userId}-`

export type RecordKind = 'event' | 'exception'
type SavedRange = { key: string; from: string; to: string; savedAt: number; data: OccurrenceList }
type SavedRecord = { key: string; kind: RecordKind; id: string; savedAt: number; data: unknown }
export type Saved<T> = { savedAt: number; data: T }
/** Data read from the device carries when it was saved (ms); server data does not. */
export type Copy<T> = T & { fromDevice?: number }

class CalendarDexie extends Dexie {
  ranges!: EntityTable<SavedRange, 'key'>
  records!: EntityTable<SavedRecord, 'key'>

  constructor(name: string) {
    super(name)
    this.version(1).stores({ ranges: 'key', records: 'key' })
  }
}

const usable = () => typeof indexedDB !== 'undefined' && !!indexedDB

/** Opens the database for one operation (short connections never block a delete). null without IndexedDB. */
async function withDb<R>(userId: string, householdId: string, fn: (db: CalendarDexie) => Promise<R>): Promise<R | null> {
  if (!usable()) return null
  const db = new CalendarDexie(calendarDbName(userId, householdId))
  try {
    return await fn(db)
  } finally {
    db.close()
  }
}

const rangeKey = (from: string, to: string) => `${from}|${to}`
const recordKey = (kind: RecordKind, id: string) => `${kind}:${id}`

/** Saves an /occurrences answer and prunes what falls outside today ± 3 months (and the details no range shows). */
export async function saveRange(userId: string, householdId: string, list: OccurrenceList, now = Date.now()): Promise<void> {
  const today = list.today || list.from
  const min = addDays(today, -KEEP_DAYS)
  const max = addDays(today, KEEP_DAYS)
  const keep = (r: { from: string; to: string }) => r.to >= min && r.from <= max
  await withDb(userId, householdId, (db) =>
    db.transaction('rw', [db.ranges, db.records], async () => {
      if (keep(list)) await db.ranges.put({ key: rangeKey(list.from, list.to), from: list.from, to: list.to, savedAt: now, data: list })
      const ranges = await db.ranges.toArray()
      const old = ranges.filter((r) => !keep(r))
      await db.ranges.bulkDelete(old.map((r) => r.key))
      const shown = new Set<string>()
      for (const r of ranges) {
        if (!keep(r)) continue
        for (const o of r.data.items) {
          shown.add(recordKey('event', o.event))
          if (o.exception) shown.add(recordKey('exception', o.exception))
        }
      }
      const records = await db.records.toArray()
      await db.records.bulkDelete(records.filter((r) => !shown.has(r.key)).map((r) => r.key))
    }),
  )
}

/** The saved answer for [from, to], or the part of a saved range that covers it; null if none. */
export async function readRange(userId: string, householdId: string, from: string, to: string): Promise<Saved<OccurrenceList> | null> {
  const found = await withDb(userId, householdId, async (db) => {
    const exact = await db.ranges.get(rangeKey(from, to))
    if (exact) return { savedAt: exact.savedAt, data: exact.data }
    const cover = (await db.ranges.toArray())
      .filter((r) => r.from <= from && r.to >= to)
      .sort((a, b) => b.savedAt - a.savedAt)[0]
    if (!cover) return null
    const items = cover.data.items.filter((o) => o.days.some((d) => d >= from && d <= to))
    return { savedAt: cover.savedAt, data: { ...cover.data, from, to, items } }
  })
  return found ?? null
}

export async function saveRecord<T extends { id: string }>(userId: string, householdId: string, kind: RecordKind, data: T, now = Date.now()): Promise<void> {
  await withDb(userId, householdId, (db) => db.records.put({ key: recordKey(kind, data.id), kind, id: data.id, savedAt: now, data }))
}

export async function readRecord<T = unknown>(userId: string, householdId: string, kind: RecordKind, id: string): Promise<Saved<T> | null> {
  const r = await withDb(userId, householdId, (db) => db.records.get(recordKey(kind, id)))
  return r ? { savedAt: r.savedAt, data: r.data as T } : null
}

async function forgetRecord(userId: string, householdId: string, kind: RecordKind, id: string): Promise<void> {
  await withDb(userId, householdId, (db) => db.records.delete(recordKey(kind, id)))
}

/** Deletes the user's copy of one household (403: removed from it or module disabled). */
export async function deleteCalendarDb(userId: string, householdId: string): Promise<void> {
  if (!usable()) return
  await Dexie.delete(calendarDbName(userId, householdId))
}

/** Deletes every calendar copy of the user on this device. */
export async function deleteUserCalendarDbs(userId: string): Promise<void> {
  if (!usable()) return
  const names = (await Dexie.getDatabaseNames()).filter((n) => n.startsWith(userPrefix(userId)))
  await Promise.all(names.map((n) => Dexie.delete(n)))
}

/** No network (the request never reached the server); aborted requests are not. */
export function isNetworkError(err: unknown): boolean {
  return err instanceof ClientResponseError && err.status === 0 && !err.isAbort
}

const MINUTE = 60_000
const plural = (n: number, one: string, many: string) => `${n} ${n === 1 ? one : many}`

/** «Datos de hace X». */
export function ageLabel(savedAt: number, now = Date.now()): string {
  const minutes = Math.floor(Math.max(0, now - savedAt) / MINUTE)
  if (minutes < 1) return 'Datos de hace un momento'
  if (minutes < 60) return `Datos de hace ${plural(minutes, 'minuto', 'minutos')}`
  const hours = Math.floor(minutes / 60)
  if (hours < 24) return `Datos de hace ${plural(hours, 'hora', 'horas')}`
  return `Datos de hace ${plural(Math.floor(hours / 24), 'día', 'días')}`
}

// Households whose server could not be reached on the last calendar request.
const unreachable = new Set<string>()
const listeners = new Set<() => void>()

function setUnreachable(householdId: string, value: boolean) {
  if (unreachable.has(householdId) === value) return
  if (value) unreachable.add(householdId)
  else unreachable.delete(householdId)
  for (const l of listeners) l()
}

export const isUnreachable = (householdId: string) => unreachable.has(householdId)

function subscribe(cb: () => void) {
  listeners.add(cb)
  window.addEventListener('online', cb)
  window.addEventListener('offline', cb)
  return () => {
    listeners.delete(cb)
    window.removeEventListener('online', cb)
    window.removeEventListener('offline', cb)
  }
}

/** Read-only: the device has no network or the last calendar request of the household could not reach the server. */
export function useReadOnly(householdId: string): boolean {
  return useSyncExternalStore(subscribe, () => !navigator.onLine || unreachable.has(householdId))
}

const sessionUser = () => (pb.authStore.isValid ? (pb.authStore.record?.id ?? '') : '')

// The copy is a cache: failing to write or read it must never hide what the
// server answered nor the original error (same criterion as shopping/registry).
const quiet = <T>(p: Promise<T>) => p.catch(() => null)

/**
 * Server first, saving the answer under (user, household); without network,
 * the saved copy (or the original error if there is none). The key is also
 * the household's state: reachable or not.
 */
async function withCopy<T extends object>(
  householdId: string,
  fetch: () => Promise<T>,
  save: (userId: string, data: T) => Promise<void>,
  read: (userId: string) => Promise<Saved<T> | null>,
  onRejected?: (userId: string, err: ClientResponseError) => Promise<void>,
): Promise<Copy<T>> {
  const userId = sessionUser()
  try {
    const data = await fetch()
    setUnreachable(householdId, false)
    // The session may have closed or changed while the request was in flight:
    // never write the previous user's data after the logout wipe.
    if (userId && sessionUser() === userId) await quiet(save(userId, data))
    return data as Copy<T>
  } catch (err) {
    if (!isNetworkError(err)) {
      if (err instanceof ClientResponseError && err.status !== 0) {
        setUnreachable(householdId, false)
        if (userId && onRejected) await quiet(onRejected(userId, err))
      }
      throw err
    }
    setUnreachable(householdId, true)
    const saved = userId && sessionUser() === userId ? await quiet(read(userId)) : null
    if (!saved) throw err
    return { ...saved.data, fromDevice: saved.savedAt }
  }
}

/** GET /occurrences with the device copy. A 403 deletes the household's copy. */
export function withDeviceCopy(householdId: string, from: string, to: string, fetch: () => Promise<OccurrenceList>): Promise<Copy<OccurrenceList>> {
  return withCopy(
    householdId,
    fetch,
    (userId, data) => saveRange(userId, householdId, data),
    (userId) => readRange(userId, householdId, from, to),
    async (userId, err) => {
      if (err.status === 403) await deleteCalendarDb(userId, householdId)
    },
  )
}

/** An event or exception detail with the device copy. A 404 forgets it; a 403 deletes the household's copy. */
export function withDeviceRecord<T extends { id: string }>(householdId: string, kind: RecordKind, id: string, fetch: () => Promise<T>): Promise<Copy<T>> {
  return withCopy(
    householdId,
    fetch,
    (userId, data) => saveRecord(userId, householdId, kind, data),
    (userId) => readRecord<T>(userId, householdId, kind, id),
    async (userId, err) => {
      if (err.status === 403) await deleteCalendarDb(userId, householdId)
      else if (err.status === 404) await forgetRecord(userId, householdId, kind, id)
    },
  )
}

// Back online: the next request decides again (the copies are refetched as stale).
if (typeof window !== 'undefined') window.addEventListener('online', () => {
  for (const h of [...unreachable]) setUnreachable(h, false)
})

let lastUserId = sessionUser()

// Logout or another user: the previous user's copies are deleted (best
// effort, like the core logout) and no household stays "unreachable". The
// core logout wiping all IndexedDB is the backstop if this deletion fails.
pb.authStore.onChange(() => {
  const current = sessionUser()
  const previous = lastUserId
  lastUserId = current
  if (previous && previous !== current) {
    for (const h of [...unreachable]) setUnreachable(h, false)
    void deleteUserCalendarDbs(previous).catch(() => undefined)
  }
})
