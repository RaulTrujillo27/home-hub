// Assistant API (docs/modules/assistant.md): status, propose and confirm
// under /api/m/assistant. Nothing is cached but the status: the sentence and
// the proposal live only in React state (never in the URL, localStorage,
// IndexedDB nor the service worker, which never handles /api).
import { queryOptions } from '@tanstack/react-query'
import { ClientResponseError } from 'pocketbase'
import { pb } from '../../lib/pb'
import { expectedMessage, moduleKey } from '../contract'

export const ASSISTANT_ID = 'assistant'
/** Public ids of the target modules (optional dependencies, #161). */
export const TARGETS = ['shopping', 'calendar', 'chores'] as const
export type Target = (typeof TARGETS)[number]

export const MAX_TEXT = 500
export const MAX_CARDS = 20
export const MAX_NAME = 100
export const MAX_UNIT = 20
export const MAX_QUANTITY = 1000
export const MAX_EVENT_TITLE = 100
export const MAX_CHORE_TITLE = 60

export type Kind = 'shopping' | 'event' | 'chore'
export type EventRepeat = 'none' | 'daily' | 'weekly' | 'monthly' | 'yearly'
export type ChoreRepeat = 'once' | 'every_days' | 'weekdays' | 'monthly'
export type Weekday = 'mon' | 'tue' | 'wed' | 'thu' | 'fri' | 'sat' | 'sun'

/** One proposal, as propose answers it and confirm takes it back. Absent = empty. */
export type Card = {
  kind: Kind
  name?: string
  quantity?: number
  unit?: string
  /** Shopping list id; absent = the default list. */
  list?: string
  title?: string
  /** YYYY-MM-DD, household-local. Event: absent = ask the day. */
  day?: string
  /** HH:MM local; absent = all day. */
  time?: string
  repeat?: EventRepeat | ChoreRepeat
  interval_days?: number
  weekdays?: Weekday[]
  month_day?: number
  /** Chore: YYYY-MM-DD; absent = today (repeating) or undated (once). */
  first_day?: string
  /** Member user ids; absent = everyone (event) or anyone (chore). */
  people?: string[]
  /** Propose only: the text named someone unknown or ambiguous. */
  ask_who?: boolean
}

export type Unclear = { text: string; reason: string }
export type Proposal = { items: Card[]; not_understood: Unclear[]; message?: string }
export type Status = { available: boolean; busy: boolean; modules: string[] }
export type Created = { kind: Kind; id: string; link: string }

export const statusKey = (householdId: string) => moduleKey(householdId, ASSISTANT_ID, 'status')

const base = (householdId: string) => `/api/m/assistant/households/${encodeURIComponent(householdId)}`

const throwOnError = (err: unknown) => expectedMessage(err, { hub: true }) === null
const retry = (count: number, err: unknown) => throwOnError(err) && count < 1

/** Whether the engine is up and which target modules are active (it changes: never kept for long). */
export const statusQuery = (householdId: string) =>
  queryOptions({
    queryKey: statusKey(householdId),
    queryFn: () => pb.send<Status>(`${base(householdId)}/status`, { method: 'GET', requestKey: null }),
    staleTime: 0,
    gcTime: 0,
    retry,
    throwOnError,
  })

/** Asks for proposals; saves nothing. Aborting `signal` cancels the inference on the server. */
export function propose(householdId: string, text: string, signal: AbortSignal) {
  return pb.send<Proposal>(`${base(householdId)}/propose`, { method: 'POST', body: { text }, signal, requestKey: null })
}

/** Saves the cards the person kept (all or nothing, D5), without the text. */
export function confirm(householdId: string, items: Card[]) {
  return pb.send<{ created: Created[] }>(`${base(householdId)}/confirm`, { method: 'POST', body: { items }, requestKey: null })
}

/** What went wrong asking for a proposal; `unexpected` goes to the ErrorBoundary. */
export type ProposeFailure =
  | { kind: 'cancelled' }
  | { kind: 'offline' | 'busy' | 'unavailable' | 'timeout' | 'error'; message: string }
  | { kind: 'unexpected' }

const UNAVAILABLE = 'El asistente no está disponible ahora mismo.'
const TIMEOUT = 'El asistente ha tardado demasiado.'
export const OFFLINE = 'Sin conexión. El asistente necesita conexión con el servidor; tu texto sigue aquí para cuando vuelvas a tener red.'

const sentence = (s: string) => (/[.!?]$/.test(s) ? s : `${s}.`)

export function proposeFailure(err: unknown): ProposeFailure {
  if (!(err instanceof ClientResponseError)) return { kind: 'unexpected' }
  if (err.isAbort) return { kind: 'cancelled' }
  const message = typeof err.response?.message === 'string' ? err.response.message : ''
  if (err.status === 0) return { kind: 'offline', message: OFFLINE }
  if (err.status === 503) {
    return /ocupado/i.test(message) ? { kind: 'busy', message: sentence(message) } : { kind: 'unavailable', message: UNAVAILABLE }
  }
  if (err.status === 504) return { kind: 'timeout', message: message ? sentence(message) : TIMEOUT }
  const expected = expectedMessage(err, { hub: true })
  return expected === null ? { kind: 'unexpected' } : { kind: 'error', message: sentence(expected) }
}

/** What went wrong saving: on a card (`index`), for all of them, or unexpected. */
export type ConfirmFailure = { index?: number; message: string } | null

export function confirmFailure(err: unknown): ConfirmFailure {
  if (!(err instanceof ClientResponseError)) return null
  if (err.status === 0) return { message: 'Sin conexión. No se ha guardado nada; inténtalo de nuevo cuando tengas red.' }
  const expected = expectedMessage(err, { hub: true })
  if (expected === null) return null
  const index = err.response?.data?.index
  if (typeof index === 'number' && Number.isInteger(index) && index >= 0) {
    return { index, message: expected.replace(/^Tarjeta \d+: /, '') }
  }
  return { message: expected }
}
