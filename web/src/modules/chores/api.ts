// Chores API (docs/modules/chores.md): tasks and history through the records
// API; the agenda and the actions (done, skip, postpone, undo) through
// /api/m/chores. The web never computes repetitions: every day comes from the
// agenda. Every cache key lives under its household.
import { queryOptions } from '@tanstack/react-query'
import { ClientResponseError, type RecordModel } from 'pocketbase'
import { pb } from '../../lib/pb'
import { expectedMessage, moduleKey } from '../contract'
import { monthRange, type Month } from './days'
import type { Repeat } from './repeat'

export const CHORES_ID = 'chores'
export const MAX_TITLE = 60
export const MAX_ICON = 16

export type AssignMode = 'fixed' | 'rotation' | 'anyone'

export type Task = RecordModel &
  Repeat & {
    household: string
    title: string
    icon: string
    /** The pending vez; for a task done once (`repeat = once`) its day or empty (undated, #173). */
    due_on: string
    /** Only for a task done once: already done (out of the lists, D5). Moved by the server. */
    done: boolean
    assign_mode: AssignMode
    /** Compatibility: the first of `assignees`. */
    assignee: string
    /** Specific people (fixed), 1–20, in order. */
    assignees: string[]
    rotation: string[]
    turn: string
    paused: boolean
    created_by: string
    updated_by: string
  }

export type Completion = RecordModel & {
  household: string
  task: string
  task_title: string
  kind: 'done' | 'skipped'
  done_by: string
  /** Who it fell to (empty = anyone); `due_to` is the first one. */
  due_to_people?: string[]
  due_to: string
  /** Empty for the mark of an undated task. */
  due_on: string
  done_at: string
}

export type AgendaItem = {
  task: string
  title: string
  icon: string
  /** Local day (YYYY-MM-DD) of this vez in the household zone. */
  day: string
  due_on: string
  assign_mode: AssignMode
  /** The first of `assignees` (compatibility); '' = anyone. */
  assignee: string
  /** Who it falls to (specific people or whose turn it is); [] = anyone. */
  assignees?: string[]
  /** The task's pending vez (the only one that can be marked). */
  pending: boolean
  overdue: boolean
}

/** A pending undated task (#150): never in `items`, never overdue. */
export type UndatedItem = Pick<AgendaItem, 'task' | 'title' | 'icon' | 'assign_mode' | 'assignee' | 'assignees'>

export type Agenda = { from: string; to: string; today: string; timezone: string; items: AgendaItem[]; undated?: UndatedItem[] }

/** As a row of the agenda: no day (marking it sends no `due_on`), always pending. */
export const undatedAsItem = (u: UndatedItem): AgendaItem => ({ ...u, day: '', due_on: '', pending: true, overdue: false })

export const choresKey = (householdId: string) => moduleKey(householdId, CHORES_ID)
export const agendaKey = (householdId: string) => moduleKey(householdId, CHORES_ID, 'agenda')
export const tasksKey = (householdId: string) => moduleKey(householdId, CHORES_ID, 'tasks')
export const historyKey = (householdId: string) => moduleKey(householdId, CHORES_ID, 'history')

const base = (householdId: string) => `/api/m/chores/households/${encodeURIComponent(householdId)}`

// Expected errors (offline, 403…) show at once with their Reintentar; only unexpected ones are retried.
const throwOnError = (err: unknown) => choresErrorMessage(err, { hub: true }) === null
const retry = (count: number, err: unknown) => throwOnError(err) && count < 1

/**
 * The next 7 days from today in the household zone (the server's default
 * range): overdue ones once, the pending vez of each task and the projected
 * ones with who they would fall to. Hoy, Semana, Por persona and the widget
 * share it.
 */
export const agendaQuery = (householdId: string) =>
  queryOptions({
    queryKey: agendaKey(householdId),
    queryFn: () => pb.send<Agenda>(`${base(householdId)}/agenda`, { method: 'GET', requestKey: null }),
    retry,
    throwOnError,
  })

/** Every active task of the household, paused ones too (at most 200); not the undated ones already done (#150 D5). */
export const tasksQuery = (householdId: string) =>
  queryOptions({
    queryKey: tasksKey(householdId),
    queryFn: () =>
      pb.collection('chores_tasks').getFullList<Task>({
        filter: pb.filter('household = {:householdId} && done = false', { householdId }),
        sort: 'title,id',
        requestKey: null,
      }),
    retry,
    throwOnError,
  })

/** Marks of a month (by `done_at` in the household zone), newest first. */
export const historyQuery = (householdId: string, month: Month, timeZone: string) =>
  queryOptions({
    queryKey: [...historyKey(householdId), month, timeZone],
    queryFn: () => {
      const { start, end } = monthRange(month, timeZone)
      return pb.collection('chores_completions').getFullList<Completion>({
        filter: pb.filter('household = {:householdId} && done_at >= {:start} && done_at < {:end}', { householdId, start, end }),
        sort: '-done_at,-id',
        requestKey: null,
      })
    },
    retry,
    throwOnError,
  })

/**
 * Tasks with marks after a past month (only their ids): their last mark is
 * not in that month, so it offers no "Deshacer" there (D13).
 */
export const laterMarksQuery = (householdId: string, month: Month, timeZone: string) =>
  queryOptions({
    queryKey: [...historyKey(householdId), month, timeZone, 'later'],
    queryFn: async () => {
      const { end } = monthRange(month, timeZone)
      const later = await pb.collection('chores_completions').getFullList<Pick<Completion, 'id' | 'task'>>({
        filter: pb.filter('household = {:householdId} && done_at >= {:end}', { householdId, end }),
        fields: 'id,task',
        requestKey: null,
      })
      return new Set(later.map((c) => c.task))
    },
    retry,
    throwOnError,
  })

/** How many marks deleting the task deletes too (D12). */
export const marksCountQuery = (householdId: string, taskId: string) =>
  queryOptions({
    queryKey: [...historyKey(householdId), 'count', taskId],
    queryFn: async () =>
      (
        await pb.collection('chores_completions').getList(1, 1, {
          filter: pb.filter('household = {:householdId} && task = {:taskId}', { householdId, taskId }),
          fields: 'id',
          requestKey: null,
        })
      ).totalItems,
    staleTime: 0,
    retry,
    throwOnError,
  })

export type TaskDraft = Repeat & {
  title: string
  icon: string
  assign_mode: AssignMode
  /** Specific people (fixed); the server mirrors the first one in `assignee`. */
  assignees: string[]
  rotation: string[]
}

/**
 * `day` (YYYY-MM-DD) is a day of the household zone; the server keeps it at
 * 12:00 local. It is the first vez of a repeating task, or the day of a task
 * done once (#173), which sends none when it is undated ('').
 */
export function createTask(householdId: string, d: TaskDraft, day: string) {
  const { title, icon, repeat, interval_days, weekdays, month_day, assign_mode, assignees, rotation } = d
  return pb.collection('chores_tasks').create<Task>({
    household: householdId, title, icon, repeat, interval_days, weekdays, month_day,
    ...(repeat === 'once' && !day ? {} : { due_on: day }),
    assign_mode, assignees, rotation,
  })
}

/**
 * The server recalculates the pending vez when the repetition changes (#150
 * D7 too); turn and done are its own. `dueOn` only for a task done once whose
 * day the form changed (#173): a YYYY-MM-DD, or '' to remove it; undefined
 * keeps it.
 */
export function updateTask(taskId: string, d: TaskDraft, dueOn?: string) {
  const { title, icon, repeat, interval_days, weekdays, month_day, assign_mode, assignees, rotation } = d
  return pb.collection('chores_tasks').update<Task>(taskId, {
    title, icon, repeat, interval_days, weekdays, month_day, assign_mode, assignees, rotation,
    ...(repeat === 'once' && dueOn !== undefined ? { due_on: dueOn } : {}),
  })
}

export function setPaused(taskId: string, paused: boolean) {
  return pb.collection('chores_tasks').update<Task>(taskId, { paused })
}

export function deleteTask(taskId: string) {
  return pb.collection('chores_tasks').delete(taskId)
}

export type MarkKind = 'done' | 'skip'
export type MarkResult = { task: Task; completion: Completion }

const taskPath = (householdId: string, taskId: string, action: string) =>
  `${base(householdId)}/tasks/${encodeURIComponent(taskId)}/${action}`

/**
 * Marks the vez `day` (YYYY-MM-DD) as done or skipped; 409 if it is no longer
 * the pending one. An undated task (`day` = '') sends no day: only "done".
 */
export function markTask(householdId: string, taskId: string, kind: MarkKind, day: string) {
  const body = day ? { due_on: day } : {}
  return pb.send<MarkResult>(taskPath(householdId, taskId, kind), { method: 'POST', body, requestKey: null })
}

/** Moves the vez `day` to `to` (YYYY-MM-DD, household days). */
export function postponeTask(householdId: string, taskId: string, day: string, to: string) {
  return pb.send<{ task: Task }>(taskPath(householdId, taskId, 'postpone'), { method: 'POST', body: { due_on: day, to }, requestKey: null })
}

/** Undoes the task's last mark (D13). */
export function undoMark(householdId: string, taskId: string, completionId: string) {
  return pb.send<{ task: Task }>(taskPath(householdId, taskId, 'undo'), { method: 'POST', body: { completion: completionId }, requestKey: null })
}

export function isStatus(err: unknown, status: number): boolean {
  return err instanceof ClientResponseError && err.status === status
}

const ACCESS_LOST = 'Ya no tienes acceso a las tareas de esta casa: te han quitado de la casa o se ha desactivado el módulo.'
// PocketBase's own (English) messages; ours from the chores hooks are Spanish.
const PB_GENERIC = /^(Failed to|Something went wrong|An error occurred|The request|Invalid|Missing)/

/**
 * Spanish text for an expected chores error, or null (unexpected →
 * ErrorBoundary). The records API answers 404 both for "gone" and "not
 * allowed" (`notFound` tells which thing); our hooks and /api/m routes
 * answer in Spanish. `once`: the task being saved is done once (#173), so
 * its due_on is "la fecha", not "la primera vez".
 */
export function choresErrorMessage(err: unknown, opts: { hub?: boolean; notFound?: string; once?: boolean } = {}): string | null {
  if (!(err instanceof ClientResponseError)) return null
  if (err.status === 403) return ACCESS_LOST
  if (err.status === 404 && opts.notFound) return opts.notFound
  if (opts.hub) return expectedMessage(err, { hub: true })
  if (err.status === 404) return 'Ya no existe o no tienes permiso para cambiarlo.'
  if (err.status === 400) {
    const message = typeof err.response?.message === 'string' ? err.response.message : ''
    if (message && !PB_GENERIC.test(message)) return message
    const data = err.response?.data ?? {}
    if (data.title) return `El título es obligatorio y admite hasta ${MAX_TITLE} caracteres.`
    if (data.icon) return 'El icono no es válido.'
    if (data.interval_days || data.weekdays || data.month_day || data.repeat) return 'Revisa cómo se repite la tarea.'
    if (data.assignee || data.assignees || data.rotation || data.assign_mode) return 'Revisa a quién le toca la tarea.'
    if (data.due_on) return opts.once ? 'La fecha no es válida.' : 'La primera vez no es válida.'
    return 'No se ha podido guardar. Comprueba que Tareas sigue activo e inténtalo de nuevo.'
  }
  return expectedMessage(err)
}
