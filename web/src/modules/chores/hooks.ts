import { useCallback, useState } from 'react'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { activityKey, useHousehold, usePerson } from '../contract'
import {
  choresErrorMessage, choresKey, createTask, deleteTask, isStatus, markTask, postponeTask, setPaused, undatedAsItem, undoMark, updateTask,
  type Agenda, type AgendaItem, type MarkKind, type Task, type TaskDraft,
} from './api'
import { addDays, dayLabel, relativeDay } from './days'

export const TASK_GONE = 'Esta tarea ya no existe.'
const STALE = 'Esta tarea ya estaba hecha o ha cambiado. La lista se ha actualizado.'

const unexpected = (err: Error) => choresErrorMessage(err) === null
const unexpectedHub = (err: Error) => choresErrorMessage(err, { hub: true }) === null

/** Time zone of the household (already loaded by its layout). */
export function useHouseholdZone(householdId: string): string {
  return useHousehold(householdId)?.timezone || 'UTC'
}

/** Who a vez falls to: nickname, "Cualquiera" (empty) or "Antiguo miembro". */
export function usePersonName(householdId: string) {
  const person = usePerson(householdId)
  return useCallback((userId: string) => (userId ? person(userId, 'Antiguo miembro') : { name: 'Cualquiera', color: '' }), [person])
}

/** Overdue ones (once each, D3) and today's, in that order. */
export function todayItems(agenda: Agenda): AgendaItem[] {
  const items = agenda.items.filter((i) => i.overdue || i.day === agenda.today)
  return [...items.filter((i) => i.overdue), ...items.filter((i) => !i.overdue)]
}

/** Pending undated tasks (#150 D6) as rows: never overdue, never on a day. */
export function undatedItems(agenda: Agenda): AgendaItem[] {
  return (agenda.undated ?? []).map(undatedAsItem)
}

/** "Posponer a mañana": the day after the vez or after today, whichever is later (the server's default). */
export function postponeDefault(item: AgendaItem, today: string): string {
  return addDays(item.day > today ? item.day : today, 1)
}

/** "a mañana" or "al miércoles, 2 de diciembre". */
export function toDayPhrase(day: string, today: string): string {
  return relativeDay(day, today) === 'Mañana' ? 'a mañana' : `al ${dayLabel(day)}`
}

export type Notice = { text: string; error?: boolean; undo?: Undo }

type Undo = { task: string; completion: string; title: string }

/**
 * Done, skip, postpone and undo for a screen (D6, D13), with its notice: what
 * happened plus "Deshacer" after a mark, or the expected error inline. A 409
 * (double tap, someone was faster) or a 404 refreshes everything.
 */
export function useChoreActions(householdId: string) {
  const qc = useQueryClient()
  const [notice, setNotice] = useState<Notice | null>(null)
  const refresh = useCallback(() => qc.invalidateQueries({ queryKey: choresKey(householdId) }), [qc, householdId])

  function failed(err: Error, stale: string | null) {
    const stalled = isStatus(err, 409) || isStatus(err, 404)
    const text = stalled && stale ? stale : choresErrorMessage(err, { hub: true })
    if (text) setNotice({ text, error: true })
    if (stalled) void refresh()
  }

  const mark = useMutation({
    mutationFn: (a: { item: AgendaItem; kind: MarkKind }) => markTask(householdId, a.item.task, a.kind, a.item.day),
    onMutate: () => setNotice(null),
    onSuccess: (res, a) => {
      const title = a.item.title
      const text = a.kind === 'done' ? `«${title}» hecha.` : `«${title}» saltada esta vez.`
      setNotice({ text, undo: { task: a.item.task, completion: res.completion.id, title } })
      void refresh()
    },
    onError: (err) => failed(err, STALE),
    throwOnError: unexpectedHub,
  })

  // Other expected errors (a day out of range…) are shown by the sheet that asked.
  const postpone = useMutation({
    mutationFn: (a: { item: AgendaItem; to: string; today: string }) => postponeTask(householdId, a.item.task, a.item.day, a.to),
    onMutate: () => setNotice(null),
    onSuccess: (_res, a) => {
      setNotice({ text: `«${a.item.title}» pospuesta ${toDayPhrase(a.to, a.today)}.` })
      void refresh()
    },
    onError: (err) => {
      if (isStatus(err, 409) || isStatus(err, 404)) failed(err, STALE)
    },
    throwOnError: unexpectedHub,
  })

  const undo = useMutation({
    mutationFn: (u: Undo) => undoMark(householdId, u.task, u.completion),
    onMutate: () => setNotice(null),
    onSuccess: (_res, u) => {
      setNotice({ text: `Deshecho: «${u.title}» vuelve a estar pendiente.` })
      void refresh()
    },
    onError: (err) => failed(err, null),
    throwOnError: unexpectedHub,
  })

  const busy = mark.isPending ? mark.variables.item.task : postpone.isPending ? postpone.variables.item.task : undo.isPending ? undo.variables.task : null
  return {
    notice,
    dismiss: () => setNotice(null),
    mark: (item: AgendaItem, kind: MarkKind) => mark.mutate({ item, kind }),
    postpone,
    undo: (u: Undo) => undo.mutate(u),
    busy,
  }
}

export type ChoreActions = ReturnType<typeof useChoreActions>

/** Create (task = null) or edit a task. A 404 means someone deleted it: the lists are refreshed. */
export function useSaveTask(householdId: string, task: Task | null) {
  const qc = useQueryClient()
  return useMutation({
    // `day`: first vez or day of a task done once when creating; `dueOn`: the changed day of a task done once when editing (#173).
    mutationFn: ({ draft, day, dueOn }: { draft: TaskDraft; day: string; dueOn?: string }) =>
      task ? updateTask(task.id, draft, dueOn) : createTask(householdId, draft, day),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: choresKey(householdId) })
      // Creating a task records "task_created" in the activity feed (D10).
      if (!task) void qc.invalidateQueries({ queryKey: activityKey(householdId) })
    },
    onError: (err) => {
      if (isStatus(err, 404)) void qc.invalidateQueries({ queryKey: choresKey(householdId) })
    },
    throwOnError: unexpected,
  })
}

export function useSetPaused(householdId: string) {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: ({ task, paused }: { task: Task; paused: boolean }) => setPaused(task.id, paused),
    onSettled: () => qc.invalidateQueries({ queryKey: choresKey(householdId) }),
    throwOnError: unexpected,
  })
}

export function useDeleteTask(householdId: string, task: Task) {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: () => deleteTask(task.id),
    onSettled: () => qc.invalidateQueries({ queryKey: choresKey(householdId) }),
    throwOnError: unexpected,
  })
}

/** Moves item `i` one place up (-1) or down (+1). */
export function moveItem<T>(list: T[], i: number, delta: -1 | 1): T[] {
  const j = i + delta
  if (j < 0 || j >= list.length) return list
  const next = [...list]
  ;[next[i], next[j]] = [next[j]!, next[i]!]
  return next
}
