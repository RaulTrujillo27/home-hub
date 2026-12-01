// Calendar API (spec #131 §5): events through the records API (create, edit
// "todos", delete "todos", the detail); occurrences of a range and "solo
// este" through /api/m/calendar. The web never computes repetitions: every
// day comes from GET /occurrences. Every cache key lives under its household.
// Reads keep a copy on the device for read-only use without network (offline.ts).
import { queryOptions } from '@tanstack/react-query'
import { ClientResponseError, type RecordModel } from 'pocketbase'
import { pb } from '../../lib/pb'
import { expectedMessage, moduleKey } from '../contract'
import { withDeviceCopy, withDeviceRecord } from './offline'
import type { RepeatKind } from './repeat'

export const CALENDAR_ID = 'calendar'
export const MAX_TITLE = 100
export const MAX_LOCATION = 200
export const MAX_NOTES = 2000
/** Longest range GET /occurrences accepts (both ends included). */
export const AGENDA_DAYS = 60

export type Color = 'blue' | 'green' | 'orange' | 'red' | 'purple' | 'teal' | 'pink' | 'gray'
export type Reminder = 'none' | '10m' | '1h' | '1d'

/** Fields an occurrence ("solo este") can change. */
export type EventFields = {
  title: string
  all_day: boolean
  /** UTC instant, or a household day "YYYY-MM-DD" when all_day (the server keeps it at 12:00 local). */
  start: string
  end: string
  members: string[]
  location: string
  notes: string
  color: Color
  reminder: Reminder
}

export type EventDraft = EventFields & { repeat: RepeatKind; repeat_until: string }

export type CalendarEvent = RecordModel &
  EventDraft & {
    household: string
    created_by: string
    updated_by: string
  }

export type CalendarException = RecordModel &
  EventFields & {
    household: string
    event: string
    occurrence_day: string
    kind: 'cancelled' | 'modified'
  }

export type Occurrence = {
  event: string
  /** Key of the occurrence: original local start day of the series. */
  day: string
  start: string
  end: string
  all_day: boolean
  title: string
  color: Color
  members: string[]
  location: string
  has_notes: boolean
  reminder: Reminder
  recurring: boolean
  /** Id of the modified exception behind it, or ''. */
  exception: string
  /** Local days it covers. */
  days: string[]
}

export type OccurrenceList = { from: string; to: string; today: string; timezone: string; truncated: boolean; items: Occurrence[] }

export const calendarKey = (householdId: string) => moduleKey(householdId, CALENDAR_ID)
export const occurrencesKey = (householdId: string, from: string, to: string) => moduleKey(householdId, CALENDAR_ID, 'occurrences', from, to)
export const eventKey = (householdId: string, eventId: string) => moduleKey(householdId, CALENDAR_ID, 'event', eventId)
const exceptionKey = (householdId: string, id: string) => moduleKey(householdId, CALENDAR_ID, 'exception', id)
const exceptionsKey = (householdId: string, eventId: string) => moduleKey(householdId, CALENDAR_ID, 'exceptions', eventId)

const base = (householdId: string) => `/api/m/calendar/households/${encodeURIComponent(householdId)}`

// Expected errors (offline, 403…) show at once with their Reintentar; only unexpected ones are retried.
const throwOnError = (err: unknown) => calendarErrorMessage(err, { hub: true }) === null
const retry = (count: number, err: unknown) => throwOnError(err) && count < 1

// A copy read from the device is stale at once: it is asked again when the network returns.
const STALE_MS = 30_000
const staleTime = (q: { state: { data?: { fromDevice?: number } } }) => (q.state.data?.fromDevice ? 0 : STALE_MS)

/** Occurrences covering [from, to] (household days, 1–62 days); without network, the copy already seen. */
export const occurrencesQuery = (householdId: string, from: string, to: string) =>
  queryOptions({
    queryKey: occurrencesKey(householdId, from, to),
    queryFn: () =>
      withDeviceCopy(householdId, from, to, () => {
        const q = new URLSearchParams({ from, to })
        return pb.send<OccurrenceList>(`${base(householdId)}/occurrences?${q}`, { method: 'GET', requestKey: null })
      }),
    staleTime,
    retry,
    throwOnError,
  })

const recordThrow = (err: unknown) => calendarErrorMessage(err) === null
const recordRetry = (count: number, err: unknown) => recordThrow(err) && count < 1

/** The event (series) with its notes and repetition; without network, the copy already seen. */
export const eventQuery = (householdId: string, eventId: string) =>
  queryOptions({
    queryKey: eventKey(householdId, eventId),
    queryFn: () =>
      withDeviceRecord(householdId, 'event', eventId, () => pb.collection('calendar_events').getOne<CalendarEvent>(eventId, { requestKey: null })),
    staleTime,
    retry: recordRetry,
    throwOnError: recordThrow,
  })

/** A modified occurrence (its own notes); without network, the copy already seen. */
export const exceptionQuery = (householdId: string, exceptionId: string) =>
  queryOptions({
    queryKey: exceptionKey(householdId, exceptionId),
    queryFn: () =>
      withDeviceRecord(householdId, 'exception', exceptionId, () =>
        pb.collection('calendar_exceptions').getOne<CalendarException>(exceptionId, { requestKey: null })),
    staleTime,
    retry: recordRetry,
    throwOnError: recordThrow,
  })

/** Days of a series changed or deleted one by one (lost if "todos" changes the time). */
export const exceptionsQuery = (householdId: string, eventId: string) =>
  queryOptions({
    queryKey: exceptionsKey(householdId, eventId),
    queryFn: () =>
      pb.collection('calendar_exceptions').getFullList<Pick<CalendarException, 'id' | 'kind'>>({
        filter: pb.filter('household = {:householdId} && event = {:eventId}', { householdId, eventId }),
        fields: 'id,kind',
        requestKey: null,
      }),
    staleTime: 0,
    retry: recordRetry,
    throwOnError: recordThrow,
  })

export function createEvent(householdId: string, d: EventDraft) {
  return pb.collection('calendar_events').create<CalendarEvent>({ household: householdId, ...d })
}

/** "Todos": changes the series (and also its past occurrences, D5). */
export function updateEvent(eventId: string, d: EventDraft) {
  return pb.collection('calendar_events').update<CalendarEvent>(eventId, d)
}

/** "Todos": deletes the series and its exceptions. */
export function deleteEvent(eventId: string) {
  return pb.collection('calendar_events').delete(eventId)
}

const occurrencePath = (householdId: string, eventId: string, day: string) =>
  `${base(householdId)}/events/${encodeURIComponent(eventId)}/occurrences/${encodeURIComponent(day)}`

/** "Solo este": saves the fields of the occurrence `day` of a series. */
export function editOccurrence(householdId: string, eventId: string, day: string, fields: EventFields) {
  return pb.send<{ exception: CalendarException }>(occurrencePath(householdId, eventId, day), { method: 'PUT', body: fields, requestKey: null })
}

/** "Solo este": deletes the occurrence `day` of a series. */
export function cancelOccurrence(householdId: string, eventId: string, day: string) {
  return pb.send(occurrencePath(householdId, eventId, day), { method: 'DELETE', requestKey: null })
}

export function isStatus(err: unknown, status: number): boolean {
  return err instanceof ClientResponseError && err.status === status
}

export const EVENT_GONE = 'Este evento ya no existe.'
const ACCESS_LOST = 'Ya no tienes acceso al calendario de esta casa: te han quitado de la casa o se ha desactivado el módulo.'
// PocketBase's own (English) messages; ours from the calendar hooks are Spanish.
const PB_GENERIC = /^(Failed to|Something went wrong|An error occurred|The request|Invalid|Missing)/

/**
 * Spanish text for an expected calendar error, or null (unexpected →
 * ErrorBoundary). The records API answers 404 both for "gone" and "not
 * allowed"; our hooks and /api/m routes answer in Spanish.
 */
export function calendarErrorMessage(err: unknown, opts: { hub?: boolean } = {}): string | null {
  if (!(err instanceof ClientResponseError)) return null
  if (err.status === 403) return ACCESS_LOST
  const message = typeof err.response?.message === 'string' ? err.response.message : ''
  if (err.status === 404) return opts.hub && message && !PB_GENERIC.test(message) && !/wasn't found/.test(message) ? message : EVENT_GONE
  if (opts.hub) return expectedMessage(err, { hub: true })
  if (err.status === 400) {
    if (message && !PB_GENERIC.test(message)) return message
    const data = err.response?.data ?? {}
    if (data.title) return `El título es obligatorio y admite hasta ${MAX_TITLE} caracteres.`
    if (data.location) return `El lugar admite hasta ${MAX_LOCATION} caracteres.`
    if (data.notes) return `Las notas admiten hasta ${MAX_NOTES} caracteres.`
    if (data.start || data.end || data.repeat_until) return 'Revisa las fechas del evento.'
    return 'No se ha podido guardar. Comprueba que Calendario sigue activo e inténtalo de nuevo.'
  }
  return expectedMessage(err)
}
