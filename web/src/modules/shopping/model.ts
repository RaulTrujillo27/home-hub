// Pure domain logic of the shopping list (docs/modules/shopping.md): types,
// fixed categories, drafts, ids, grouping and how pending local operations
// are laid over the server state. No I/O here, so all of it is unit-tested.
import { toIsoUtc } from '../contract'

export const SHOPPING_ID = 'shopping'

export const MAX_NAME = 100
export const MAX_UNIT = 20
export const MAX_NOTE = 300
export const MAX_QUANTITY = 99999
export const MAX_LIST_NAME = 60
/** Server limit per sync request (ARCHITECTURE §7.1). */
export const MAX_OPS = 100

/** Fixed categories (D2), in the default order, with their Spanish labels. */
export const CATEGORIES = [
  ['fruit_veg', 'Frutas y verduras'],
  ['meat_fish', 'Carne y pescado'],
  ['dairy_eggs', 'Lácteos y huevos'],
  ['bakery', 'Panadería'],
  ['pantry', 'Despensa'],
  ['frozen', 'Congelados'],
  ['drinks', 'Bebidas'],
  ['cleaning', 'Limpieza'],
  ['hygiene', 'Higiene'],
  ['other', 'Otros'],
] as const

export type Category = (typeof CATEGORIES)[number][0]
export const DEFAULT_ORDER: Category[] = CATEGORIES.map(([c]) => c)
const LABELS = Object.fromEntries(CATEGORIES) as Record<Category, string>
export const NO_CATEGORY_LABEL = 'Sin categoría'

export function categoryLabel(c: string): string {
  return isCategory(c) ? LABELS[c] : NO_CATEGORY_LABEL
}

export function isCategory(c: unknown): c is Category {
  return typeof c === 'string' && c in LABELS
}

/** Unit suggestions (D9); free text is allowed too. */
export const UNIT_SUGGESTIONS = ['ud', 'kg', 'g', 'l', 'ml', 'paquete']

export type ShoppingList = {
  id: string
  household: string
  name: string
  is_default: boolean
  position: number
  created: string
  updated: string
}

export type Item = {
  id: string
  household: string
  list: string
  name: string
  /** 0 = no quantity ("lo que haga falta"). */
  quantity: number
  unit: string
  category: Category | ''
  note: string
  added_by: string
  checked: boolean
  checked_by: string
  /** UTC; '' when unchecked. */
  checked_at: string
  source: string
  /** Last server revision seen (0 = not on the server yet). */
  rev: number
  created: string
  updated: string
  /** Local only: number of operations not yet confirmed by the server. */
  pending?: number
}

export type Suggestion = {
  id: string
  name: string
  name_key: string
  category: string
  unit: string
  uses: number
  last_used: string
}

/** Fields a client may send for an item. */
export type ItemFields = {
  list?: string
  name?: string
  quantity?: number
  unit?: string
  category?: Category | ''
  note?: string
  checked?: boolean
}

export type OpKind = 'create' | 'update' | 'delete'

/** One queued local change of the item `target`. */
export type OutboxEntry = {
  seq?: number
  opId: string
  kind: OpKind
  target: string
  baseRev: number
  fields: ItemFields
  /** Product name when queued, for notices about it (D1). */
  label: string
  queuedAt: string
}

export type SyncResult = {
  opId: string
  status: 'applied' | 'already_applied' | 'rejected'
  reason?: string
  ignored?: string[]
  deleted?: boolean
  deletedBy?: string
  record: Item | null
}

/** A visible notice about something the server did not accept. */
export type Notice = {
  id?: number
  /** "deleted": someone else deleted the product (D1); "rejected": refused with a reason. */
  kind: 'deleted' | 'rejected'
  label: string
  reason: string
  /** Who deleted it (user id), for "<quién> borró «leche»". */
  by: string
}

const ID_CHARS = 'abcdefghijklmnopqrstuvwxyz0123456789'
const OP_CHARS = 'ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789'

function randomString(length: number, alphabet: string): string {
  const bytes = crypto.getRandomValues(new Uint8Array(length))
  // 256 is not a multiple of the alphabet size: draw again when biased.
  const limit = 256 - (256 % alphabet.length)
  let out = ''
  for (const b of bytes) {
    if (b < limit) out += alphabet[b % alphabet.length]
  }
  return out.length === length ? out : out + randomString(length - out.length, alphabet)
}

/** Item id generated on the client: 15 characters [a-z0-9], PocketBase format. */
export const newItemId = () => randomString(15, ID_CHARS)
/** Operation id: [A-Za-z0-9]{20}, unique per operation (server idempotency key). */
export const newOpId = () => randomString(20, OP_CHARS)

/** Suggestion key, as the server builds it: lower case and single spaces. */
export function normalizeKey(name: string): string {
  return name.trim().split(/\s+/).join(' ').toLowerCase()
}

/** "1,5" or "1.5" → 1.5; '' → 0; null when not a valid quantity. */
export function parseQuantity(raw: string): number | null {
  const s = raw.trim().replace(',', '.')
  if (!s) return 0
  if (!/^\d+(\.\d+)?$/.test(s)) return null
  const n = Number(s)
  return n >= 0 && n <= MAX_QUANTITY ? n : null
}

const quantityFormat = new Intl.NumberFormat('es-ES', { maximumFractionDigits: 3 })

/** Quantity for display ("1,5 kg"); '' when there is none. */
export function formatQuantity(quantity: number, unit: string): string {
  if (!quantity) return unit.trim()
  return [quantityFormat.format(quantity), unit.trim()].filter(Boolean).join(' ')
}

/** Quantity for an input ("1,5"); '' when there is none. */
export const quantityInput = (q: number) => (q ? quantityFormat.format(q).replace(/\./g, '') : '')

export type ItemDraft = { name: string; quantity: string; unit: string; category: Category | ''; note: string; list: string }

/** Spanish message for a draft the server would reject, or null. */
export function validateDraft(d: ItemDraft): string | null {
  const name = d.name.trim()
  if (!name) return 'Escribe el nombre del producto.'
  if (name.length > MAX_NAME) return `El nombre admite hasta ${MAX_NAME} caracteres.`
  if (parseQuantity(d.quantity) === null) return 'La cantidad debe ser un número entre 0 y 99999 (por ejemplo, 1,5).'
  if (d.unit.trim().length > MAX_UNIT) return `La unidad admite hasta ${MAX_UNIT} caracteres.`
  if (d.note.trim().length > MAX_NOTE) return `La nota admite hasta ${MAX_NOTE} caracteres.`
  return null
}

/** Draft → fields to send (only valid drafts). */
export function draftFields(d: ItemDraft): Required<Omit<ItemFields, 'checked'>> {
  return {
    name: d.name.trim(),
    quantity: parseQuantity(d.quantity) ?? 0,
    unit: d.unit.trim(),
    category: d.category,
    note: d.note.trim(),
    list: d.list,
  }
}

/** Only the fields whose value differs from the item. */
export function changedFields(item: Item, fields: ItemFields): ItemFields {
  const out: ItemFields = {}
  for (const [k, v] of Object.entries(fields) as [keyof ItemFields, never][]) {
    if (v !== undefined && item[k] !== v) out[k] = v
  }
  return out
}

/** The item after a local change by `userId` at `now` (UTC ISO). */
export function applyFields(item: Item, fields: ItemFields, userId: string, now: string): Item {
  const next: Item = { ...item, ...fields }
  if (fields.checked === true && !item.checked) Object.assign(next, { checked_by: userId, checked_at: now })
  if (fields.checked === false) Object.assign(next, { checked_by: '', checked_at: '' })
  return next
}

/** Server record → local item (drops PocketBase extras, normalizes empties). */
export function toItem(r: Record<string, unknown>): Item {
  const s = (k: string) => (typeof r[k] === 'string' ? (r[k] as string) : '')
  return {
    id: s('id'),
    household: s('household'),
    list: s('list'),
    name: s('name'),
    quantity: typeof r.quantity === 'number' ? r.quantity : 0,
    unit: s('unit'),
    category: isCategory(r.category) ? r.category : '',
    note: s('note'),
    added_by: s('added_by'),
    checked: r.checked === true,
    checked_by: s('checked_by'),
    checked_at: s('checked_at'),
    source: s('source') || 'manual',
    rev: typeof r.rev === 'number' ? r.rev : 0,
    created: s('created'),
    updated: s('updated'),
  }
}

export function toList(r: Record<string, unknown>): ShoppingList {
  const s = (k: string) => (typeof r[k] === 'string' ? (r[k] as string) : '')
  return {
    id: s('id'),
    household: s('household'),
    name: s('name'),
    is_default: r.is_default === true,
    position: typeof r.position === 'number' ? r.position : 0,
    created: s('created'),
    updated: s('updated'),
  }
}

/**
 * Lays the pending operations of one item over its server state, in queue
 * order: what the user sees until the server confirms them. null = deleted
 * locally (or it does not exist yet and nothing creates it).
 */
export function rebase(server: Item | null, pending: OutboxEntry[], userId: string, householdId: string): Item | null {
  let item = server
  for (const op of pending) {
    if (op.kind === 'delete') return null
    if (op.kind === 'create') {
      // Already on the server: the create was applied; keep the server state.
      if (!item) item = applyFields(blankItem(op.target, householdId, userId, op.queuedAt), op.fields, userId, op.queuedAt)
    } else if (op.kind === 'update' && item) {
      item = applyFields(item, op.fields, userId, op.queuedAt)
    }
  }
  if (!item) return null
  return pending.length ? { ...item, pending: pending.length } : withoutPending(item)
}

function withoutPending(item: Item): Item {
  const { pending: _pending, ...rest } = item
  void _pending
  return rest
}

export function blankItem(id: string, householdId: string, userId: string, now: string): Item {
  return {
    id,
    household: householdId,
    list: '',
    name: '',
    quantity: 0,
    unit: '',
    category: '',
    note: '',
    added_by: userId,
    checked: false,
    checked_by: '',
    checked_at: '',
    source: 'manual',
    rev: 0,
    created: now,
    updated: now,
  }
}

/** A valid stored order (each category once), else the default one. */
export function normalizeOrder(order: unknown): Category[] {
  if (!Array.isArray(order) || order.length !== DEFAULT_ORDER.length) return DEFAULT_ORDER
  const set = new Set(order)
  return set.size === DEFAULT_ORDER.length && order.every(isCategory) ? (order as Category[]) : DEFAULT_ORDER
}

/** Moves the category at `index` one place up (-1) or down (+1). */
export function moveCategory(order: Category[], index: number, delta: -1 | 1): Category[] {
  const to = index + delta
  if (to < 0 || to >= order.length) return order
  const next = [...order]
  ;[next[index], next[to]] = [next[to]!, next[index]!]
  return next
}

export type Group = { key: string; label: string; items: Item[] }

const byCreated = (a: Item, b: Item) => toIsoUtc(a.created).localeCompare(toIsoUtc(b.created)) || a.id.localeCompare(b.id)

/**
 * Items of one list for the screen: unchecked ones grouped by category in the
 * household order (no category last), oldest first; checked ones apart, most
 * recently checked first.
 */
export function groupItems(items: Item[], listId: string, order: Category[]): { groups: Group[]; checked: Item[] } {
  const mine = items.filter((i) => i.list === listId)
  const groups: Group[] = []
  for (const key of [...order, '' as const]) {
    const inGroup = mine.filter((i) => !i.checked && (i.category || '') === key).sort(byCreated)
    if (inGroup.length) groups.push({ key: key || 'none', label: categoryLabel(key), items: inGroup })
  }
  const checked = mine
    .filter((i) => i.checked)
    .sort((a, b) => toIsoUtc(b.checked_at).localeCompare(toIsoUtc(a.checked_at)) || byCreated(a, b))
  return { groups, checked }
}

/** Lists by position, the default one first on ties, then by name. */
export function sortLists(lists: ShoppingList[]): ShoppingList[] {
  return [...lists].sort(
    (a, b) => a.position - b.position || Number(b.is_default) - Number(a.is_default) || a.name.localeCompare(b.name, 'es'),
  )
}

/** Unchecked item of the list with the same name (D7: "Ya está en la lista"). */
export function findPendingDuplicate(items: Item[], listId: string, name: string): Item | undefined {
  const key = normalizeKey(name)
  if (!key) return undefined
  return items.find((i) => i.list === listId && !i.checked && normalizeKey(i.name) === key)
}

/** Household suggestions whose name contains the text, most used first (D8). */
export function matchSuggestions(all: Suggestion[], text: string, limit = 5): Suggestion[] {
  const key = normalizeKey(text)
  if (!key) return []
  return all
    .filter((s) => s.name_key.includes(key) && s.name_key !== key)
    .sort((a, b) => b.uses - a.uses || toIsoUtc(b.last_used).localeCompare(toIsoUtc(a.last_used)))
    .slice(0, limit)
}
