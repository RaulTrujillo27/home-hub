import { useCallback, useEffect, useState, useSyncExternalStore } from 'react'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { moduleKey, useMembership } from '../contract'
import type { EngineStatus, ShoppingEngine, Snapshot } from './engine'
import { SHOPPING_ID, sortLists } from './model'
import { acquireEngine, releaseEngine } from './registry'

const idle: EngineStatus = { syncing: false, error: null, gone: false, persistent: true, fatal: null }
const noSubscribe = () => () => {}
const idleStatus = () => idle

function subscribeOnline(cb: () => void) {
  window.addEventListener('online', cb)
  window.addEventListener('offline', cb)
  return () => {
    window.removeEventListener('online', cb)
    window.removeEventListener('offline', cb)
  }
}

/** navigator.onLine, re-rendering on changes. */
export function useOnline(): boolean {
  return useSyncExternalStore(subscribeOnline, () => navigator.onLine)
}

export const localKey = (householdId: string) => moduleKey(householdId, SHOPPING_ID, 'local')

export type Shopping = {
  engine: ShoppingEngine | null
  data: Snapshot | undefined
  status: EngineStatus
  online: boolean
  /** Nothing to show yet: opening the local store or the first download. */
  loading: boolean
  /** Runs a local change; an unexpected failure reaches the ErrorBoundary. */
  run: (fn: (engine: ShoppingEngine) => Promise<unknown>) => void
}

/**
 * The household's shopping data for the current user: read from the local
 * store (TanStack Query over Dexie), kept in sync by the engine (outbox +
 * realtime) while the screen is mounted. Unexpected errors are rethrown here
 * so the ErrorBoundary shows them.
 */
export function useShopping(householdId: string): Shopping {
  const { userId } = useMembership(householdId)
  const qc = useQueryClient()
  const key = `${userId}:${householdId}`
  const [held, setHeld] = useState<{ key: string; engine: ShoppingEngine } | null>(null)
  const [error, setError] = useState<unknown>(null)

  useEffect(() => {
    if (!userId) return
    let alive = true
    let got: ShoppingEngine | null = null
    acquireEngine(userId, householdId).then(
      (engine) => {
        if (!alive) return releaseEngine(engine)
        got = engine
        setHeld({ key, engine })
      },
      (err: unknown) => {
        if (alive) setError(err)
      },
    )
    return () => {
      alive = false
      if (got) releaseEngine(got)
    }
  }, [userId, householdId, key])

  const engine = held?.key === key && !held.engine.isDisposed ? held.engine : null
  const status = useSyncExternalStore(engine?.subscribe ?? noSubscribe, engine?.getStatus ?? idleStatus)
  const online = useOnline()

  useEffect(() => {
    if (!engine) return
    return engine.subscribe(() => void qc.invalidateQueries({ queryKey: localKey(householdId), exact: true }))
  }, [engine, qc, householdId])

  // Access lost: refresh the household so the shell shows why (removed / module off).
  useEffect(() => {
    if (status.gone) void qc.invalidateQueries({ queryKey: ['household', householdId], predicate: (q) => q.queryKey[2] !== SHOPPING_ID })
  }, [status.gone, qc, householdId])

  const q = useQuery({
    queryKey: localKey(householdId),
    queryFn: () => engine!.snapshot(),
    enabled: !!engine && !status.gone,
    staleTime: Infinity,
    retry: false,
    throwOnError: true,
  })

  const run = useCallback(
    (fn: (engine: ShoppingEngine) => Promise<unknown>) => {
      if (engine) fn(engine).catch(setError)
    },
    [engine],
  )

  if (error) throw error
  if (status.fatal) throw status.fatal

  const data = engine && q.data ? q.data : undefined
  const neverSynced = !data || (!data.syncedAt && !data.lists.length)
  const loading = !status.gone && (!data || (neverSynced && !status.error && online))
  return { engine, data, status, online, loading, run }
}

/** Lists in order and the default one ("Súper", D3/D6). */
export function useLists(data: Snapshot | undefined) {
  const lists = data ? sortLists(data.lists) : []
  return { lists, defaultList: lists.find((l) => l.is_default) ?? lists[0] }
}
