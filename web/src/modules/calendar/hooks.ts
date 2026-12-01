import { useCallback } from 'react'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { activityKey, useHousehold, useMembership, usePerson } from '../contract'
import {
  calendarErrorMessage, calendarKey, cancelOccurrence, createEvent, deleteEvent, editOccurrence, isStatus, updateEvent,
  type EventDraft, type EventFields, type Occurrence,
} from './api'
import { addDays, instant } from './days'

/** Time zone of the household (already loaded by its layout). */
export function useHouseholdZone(householdId: string): string {
  return useHousehold(householdId)?.timezone || 'UTC'
}

export type PersonChip = { id: string; name: string; avatarName: string; color: string; you: boolean; former: boolean }

/**
 * Who an event involves: "Tú" for whoever looks, the name (and colour) of the
 * other members, "Antiguo miembro" for people who left. An empty list is
 * "Toda la casa" (shown by the caller).
 */
export function usePeople(householdId: string) {
  const person = usePerson(householdId)
  const { userId, members } = useMembership(householdId)
  return useCallback(
    (ids: string[]): PersonChip[] =>
      ids.map((id) => {
        const isMember = !!members.data?.some((m) => m.user === id)
        const p = person(id, 'Antiguo miembro')
        return { id, name: id === userId ? 'Tú' : p.name, avatarName: isMember ? p.name : '?', color: p.color, you: id === userId, former: !isMember }
      }),
    [person, userId, members.data],
  )
}

/** Occurrences of each day of [from, to] (an event of several days appears on each one), in server order. */
export function groupByDay(items: Occurrence[], from: string, to: string): Map<string, Occurrence[]> {
  const out = new Map<string, Occurrence[]>()
  for (const o of items) {
    for (const d of o.days) {
      if (d < from || d > to) continue
      const list = out.get(d)
      if (list) list.push(o)
      else out.set(d, [o])
    }
  }
  return new Map([...out.entries()].sort(([a], [b]) => (a < b ? -1 : 1)))
}

export type Upcoming = { occurrence: Occurrence; day: string }

/**
 * Widget: what is left today and tomorrow (an event that has ended no
 * longer counts), each under the first of those days it covers, all-day
 * first, at most `max`.
 */
export function upcoming(items: Occurrence[], today: string, now: Date, max = 3): Upcoming[] {
  const tomorrow = addDays(today, 1)
  const list: Upcoming[] = []
  for (const o of items) {
    const day = o.days.find((d) => d === today || d === tomorrow)
    if (!day) continue
    if (!o.all_day && instant(o.end) <= now.getTime()) continue
    list.push({ occurrence: o, day })
  }
  const rank = (u: Upcoming) => (u.occurrence.all_day ? 0 : 1)
  return list
    .sort((a, b) => (a.day !== b.day ? (a.day < b.day ? -1 : 1) : rank(a) - rank(b) || instant(a.occurrence.start) - instant(b.occurrence.start)))
    .slice(0, max)
}

const unexpected = (err: Error) => calendarErrorMessage(err) === null
const unexpectedHub = (err: Error) => calendarErrorMessage(err, { hub: true }) === null

export type SaveTarget =
  | { kind: 'create' }
  | { kind: 'all'; eventId: string }
  | { kind: 'one'; eventId: string; day: string }

/** Create an event, edit "todos" (records API) or "solo este" (module route). A 404 refreshes the calendar. */
export function useSaveEvent(householdId: string, target: SaveTarget) {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: async (d: EventDraft): Promise<void> => {
      if (target.kind === 'create') await createEvent(householdId, d)
      else if (target.kind === 'all') await updateEvent(target.eventId, d)
      else {
        const fields: EventFields = {
          title: d.title, all_day: d.all_day, start: d.start, end: d.end, members: d.members, location: d.location, notes: d.notes,
          color: d.color, reminder: d.reminder,
        }
        await editOccurrence(householdId, target.eventId, target.day, fields)
      }
    },
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: calendarKey(householdId) })
      // Creating records "event_created" in the activity feed (spec §8).
      if (target.kind === 'create') void qc.invalidateQueries({ queryKey: activityKey(householdId) })
    },
    onError: (err) => {
      if (isStatus(err, 404)) void qc.invalidateQueries({ queryKey: calendarKey(householdId) })
    },
    throwOnError: target.kind === 'one' ? unexpectedHub : unexpected,
  })
}

export type DeleteTarget = { kind: 'all'; eventId: string } | { kind: 'one'; eventId: string; day: string }

/** Delete the whole event ("todos") or one occurrence ("solo este"). */
export function useDeleteEvent(householdId: string) {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (t: DeleteTarget) => (t.kind === 'all' ? deleteEvent(t.eventId) : cancelOccurrence(householdId, t.eventId, t.day)),
    onSettled: () => qc.invalidateQueries({ queryKey: calendarKey(householdId) }),
    throwOnError: unexpected,
  })
}
