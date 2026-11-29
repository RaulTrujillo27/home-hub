// Server side of the shopping list (docs/modules/shopping.md): reads through
// the records API and realtime, product writes only through the sync route,
// lists through the records API, the rest through /api/m/shopping.
import { ClientResponseError, type RecordModel } from 'pocketbase'
import { pb } from '../../lib/pb'
import { expectedMessage } from '../contract'
import {
  normalizeOrder,
  toItem,
  toList,
  type Category,
  type ItemFields,
  type ShoppingList,
  type Item,
  type Suggestion,
  type SyncResult,
} from './model'

export type SyncOp = { opId: string; type: 'create' | 'update' | 'delete'; id: string; baseRev: number; fields?: ItemFields }

export type ServerState = { lists: ShoppingList[]; items: Item[]; order: Category[]; suggestions: Suggestion[] }

export type RealtimeHandlers = {
  item: (action: string, record: Item) => void
  list: (action: string, record: ShoppingList) => void
  /** The realtime connection came back after a disconnection. */
  reconnect: () => void
}

/** What the sync engine needs from the server (a fake one in tests). */
export type ShoppingApi = {
  sync(householdId: string, ops: SyncOp[]): Promise<SyncResult[]>
  clearChecked(householdId: string, listId: string): Promise<number>
  fetchAll(householdId: string): Promise<ServerState>
  subscribe(householdId: string, handlers: RealtimeHandlers): Promise<() => void>
}

const base = (householdId: string) => `/api/m/shopping/households/${encodeURIComponent(householdId)}`
const byHousehold = (householdId: string) => pb.filter('household = {:householdId}', { householdId })

export const serverApi: ShoppingApi = {
  async sync(householdId, ops) {
    const res = await pb.send<{ results: (SyncResult & { record: Record<string, unknown> | null })[] }>(`${base(householdId)}/sync`, {
      method: 'POST',
      body: { ops },
      requestKey: null,
    })
    return res.results.map((r) => ({ ...r, record: r.record ? toItem(r.record) : null }))
  },

  async clearChecked(householdId, listId) {
    const path = `${base(householdId)}/lists/${encodeURIComponent(listId)}/clear-checked`
    return (await pb.send<{ deleted: number }>(path, { method: 'POST', requestKey: null })).deleted
  },

  async fetchAll(householdId) {
    const filter = byHousehold(householdId)
    const [lists, items, order, suggestions] = await Promise.all([
      pb.collection('shopping_lists').getFullList({ filter, requestKey: null }),
      pb.collection('shopping_items').getFullList({ filter, requestKey: null }),
      pb.collection('shopping_category_order').getFullList({ filter, requestKey: null }),
      pb.collection('shopping_suggestions').getFullList<Suggestion & RecordModel>({ filter, sort: '-uses,-last_used', requestKey: null }),
    ])
    return {
      lists: lists.map(toList),
      items: items.map(toItem),
      order: normalizeOrder(order[0]?.order),
      suggestions: suggestions.map(({ id, name, name_key, category, unit, uses, last_used }) => ({ id, name, name_key, category, unit, uses, last_used })),
    }
  },

  async subscribe(householdId, handlers) {
    const filter = byHousehold(householdId)
    let connected = false
    const unsubs = await Promise.all([
      pb.collection('shopping_items').subscribe('*', (e) => handlers.item(e.action, toItem(e.record)), { filter }),
      pb.collection('shopping_lists').subscribe('*', (e) => handlers.list(e.action, toList(e.record)), { filter }),
      // Fired on every (re)connection: the first one is the initial connect.
      pb.realtime.subscribe('PB_CONNECT', () => {
        if (connected) handlers.reconnect()
        connected = true
      }),
    ])
    return () => {
      for (const u of unsubs) void u().catch(() => undefined)
    }
  },
}

/** Lists are written through the records API (online only); the default one cannot be deleted. */
export function createList(householdId: string, name: string, position: number) {
  return pb.collection('shopping_lists').create({ household: householdId, name: name.trim(), position })
}

export function updateList(listId: string, fields: { name?: string; position?: number }) {
  return pb.collection('shopping_lists').update(listId, fields)
}

export function deleteList(listId: string) {
  return pb.collection('shopping_lists').delete(listId)
}

export async function setCategoryOrder(householdId: string, order: Category[]) {
  return (await pb.send<{ order: Category[] }>(`${base(householdId)}/category-order`, { method: 'PUT', body: { order } })).order
}

export function deleteSuggestion(householdId: string, suggestionId: string) {
  return pb.send(`${base(householdId)}/suggestions/${encodeURIComponent(suggestionId)}`, { method: 'DELETE' })
}

export function isOffline(err: unknown): boolean {
  return err instanceof ClientResponseError && err.status === 0
}

/** Retrying later may work: no network, rate limit or a server failure. */
export function isTransient(err: unknown): boolean {
  return err instanceof ClientResponseError && (err.status === 0 || err.status === 429 || err.status >= 500)
}

/** 403 from /api/m: no longer a member, or the module was disabled. */
export function isForbidden(err: unknown): boolean {
  return err instanceof ClientResponseError && err.status === 403
}

const ACCESS_LOST = 'Ya no tienes acceso a la lista de la compra de esta casa: te han quitado de la casa o se ha desactivado el módulo.'

/**
 * Spanish text for an expected shopping error, or null (unexpected →
 * ErrorBoundary). `hub: true` for our /api/m routes, whose messages are
 * already Spanish; PocketBase's records API answers in English and is mapped.
 */
export function shoppingErrorMessage(err: unknown, opts: { hub?: boolean } = {}): string | null {
  if (!(err instanceof ClientResponseError)) return null
  if (err.status === 403) return ACCESS_LOST
  if (opts.hub) return expectedMessage(err, { hub: true })
  if (err.status === 404) return 'Esa lista ya no existe o no tienes permiso para cambiarla.'
  if (err.status === 400) {
    if (err.response?.data?.name) return 'El nombre de la lista es obligatorio y admite hasta 60 caracteres.'
    return 'No se ha podido guardar. Revisa los datos e inténtalo de nuevo.'
  }
  return expectedMessage(err)
}
