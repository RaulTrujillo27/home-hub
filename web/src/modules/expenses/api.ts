// Expenses API (docs/modules/expenses.md): categories and entries through the
// records API, the report, the CSV and deleting a category through
// /api/m/expenses. Every cache key lives under its household.
import { infiniteQueryOptions, queryOptions } from '@tanstack/react-query'
import { ClientResponseError, type RecordModel } from 'pocketbase'
import { pb } from '../../lib/pb'
import { expectedMessage, moduleKey } from '../contract'
import { monthRange, type Month } from './period'

export const EXPENSES_ID = 'expenses'
export const MAX_DESCRIPTION = 120
export const MAX_CATEGORY = 40
export const PAGE_SIZE = 50

export type Category = RecordModel & { household: string; name: string; icon: string; order: number; is_default: boolean }

export type Entry = RecordModel & {
  household: string
  amount: number
  date: string
  category: string
  description: string
  paid_by: string
  created_by: string
  updated_by: string
  created: string
  updated: string
}

/** Month (`month`) or year (`year`) of the report and the CSV. */
export type Period = { month: Month } | { year: number }

export type CategoryTotal = { category: string; name: string; icon: string; total: number; count: number }
export type Report = {
  period: 'month' | 'year'
  month?: Month
  year: number
  currency: string
  timezone: string
  total: number
  count: number
  previousTotal: number
  byCategory: CategoryTotal[]
  byPerson: { user: string; total: number; count: number }[]
  unassigned: number
  months?: { month: Month; total: number; count: number }[]
}

/** List filters (D1): category id, and payer id or UNASSIGNED ("Sin indicar"); '' = all. */
export type Filters = { category: string; paidBy: string }
export const UNASSIGNED = '-'
export const NO_FILTERS: Filters = { category: '', paidBy: '' }

const all = (householdId: string) => moduleKey(householdId, EXPENSES_ID)
export const categoriesKey = (householdId: string) => moduleKey(householdId, EXPENSES_ID, 'categories')
export const entriesKey = (householdId: string) => moduleKey(householdId, EXPENSES_ID, 'entries')
export const reportKey = (householdId: string, period?: Period) =>
  period ? moduleKey(householdId, EXPENSES_ID, 'report', period) : moduleKey(householdId, EXPENSES_ID, 'report')
/** Everything of the module in a household (after a change that touches entries and totals). */
export const expensesKey = all

const base = (householdId: string) => `/api/m/expenses/households/${encodeURIComponent(householdId)}`

const periodQuery = (p: Period): Record<string, string> => ('month' in p ? { month: p.month } : { year: String(p.year) })

// Expected errors (offline, 403…) show at once with their Reintentar; only unexpected ones are retried.
const throwOnError = (err: unknown) => expensesErrorMessage(err, { hub: true }) === null
const retry = (count: number, err: unknown) => throwOnError(err) && count < 1

export const categoriesQuery = (householdId: string) =>
  queryOptions({
    queryKey: categoriesKey(householdId),
    queryFn: () =>
      pb.collection('expense_categories').getFullList<Category>({
        filter: pb.filter('household = {:householdId}', { householdId }),
        sort: 'order,name',
        requestKey: null,
      }),
    retry,
    throwOnError,
  })

/** Records filter for a month of entries in the household zone, with the list filters. */
export function entriesFilter(householdId: string, month: Month, timeZone: string, f: Filters): string {
  const { start, end } = monthRange(month, timeZone)
  let filter = pb.filter('household = {:householdId} && date >= {:start} && date < {:end}', { householdId, start, end })
  if (f.category) filter += ` && ${pb.filter('category = {:category}', { category: f.category })}`
  if (f.paidBy) filter += ` && ${pb.filter('paid_by = {:paidBy}', { paidBy: f.paidBy === UNASSIGNED ? '' : f.paidBy })}`
  return filter
}

/** Entries of a month, newest first, loaded page by page. */
export const entriesQuery = (householdId: string, month: Month, timeZone: string, f: Filters) =>
  infiniteQueryOptions({
    queryKey: [...entriesKey(householdId), month, timeZone, f.category, f.paidBy],
    queryFn: ({ pageParam }) =>
      pb.collection('expense_entries').getList<Entry>(pageParam, PAGE_SIZE, {
        filter: entriesFilter(householdId, month, timeZone, f),
        sort: '-date,-created',
        requestKey: null,
      }),
    initialPageParam: 1,
    getNextPageParam: (last) => (last.page < last.totalPages ? last.page + 1 : undefined),
    retry,
    throwOnError,
  })

export const reportQuery = (householdId: string, period: Period) =>
  queryOptions({
    queryKey: reportKey(householdId, period),
    queryFn: () => pb.send<Report>(`${base(householdId)}/report`, { method: 'GET', query: periodQuery(period), requestKey: null }),
    retry,
    throwOnError,
  })

export type EntryDraft = { amount: number; description: string; category: string; date: string; paid_by: string }

export function createEntry(householdId: string, d: EntryDraft) {
  return pb.collection('expense_entries').create<Entry>({ household: householdId, ...d })
}

export function updateEntry(entryId: string, d: EntryDraft) {
  return pb.collection('expense_entries').update<Entry>(entryId, { ...d })
}

export function deleteEntry(entryId: string) {
  return pb.collection('expense_entries').delete(entryId)
}

export type CategoryDraft = { name: string; icon: string }

export function createCategory(householdId: string, d: CategoryDraft, order: number) {
  return pb.collection('expense_categories').create<Category>({ household: householdId, name: d.name, icon: d.icon, order })
}

export function updateCategory(categoryId: string, d: CategoryDraft) {
  return pb.collection('expense_categories').update<Category>(categoryId, { name: d.name, icon: d.icon })
}

/** Saves the new positions (only the categories whose `order` changes). */
export async function saveCategoryOrder(categories: Category[]) {
  await Promise.all(
    categories.flatMap((c, i) => (c.order === i ? [] : [pb.collection('expense_categories').update<Category>(c.id, { order: i })])),
  )
}

/** D2: moves its entries to `moveTo` and deletes the category, in one server transaction. */
export async function deleteCategory(householdId: string, categoryId: string, moveTo: string) {
  const path = `${base(householdId)}/categories/${encodeURIComponent(categoryId)}`
  return (await pb.send<{ moved: number }>(path, { method: 'DELETE', query: { moveTo } })).moved
}

/**
 * D4: the CSV of a month or a year through the server (authenticated fetch →
 * file). Network failures become a ClientResponseError with status 0 so they
 * show as the usual "Sin conexión" message.
 */
export async function downloadCsv(householdId: string, period: Period) {
  const fallback = 'month' in period ? `gastos-${period.month}.csv` : `gastos-${period.year}.csv`
  const url = pb.buildURL(`${base(householdId)}/export.csv?${new URLSearchParams(periodQuery(period))}`)
  let res: Response
  try {
    res = await fetch(url, { headers: { Authorization: pb.authStore.token } })
  } catch (err) {
    throw new ClientResponseError({ url, status: 0, response: {}, originalError: err })
  }
  if (!res.ok) {
    const response = await res.json().catch(() => ({}))
    throw new ClientResponseError({ url, status: res.status, response })
  }
  const name = /filename="([^"]+)"/.exec(res.headers.get('Content-Disposition') ?? '')?.[1] ?? fallback
  const href = URL.createObjectURL(await res.blob())
  const a = document.createElement('a')
  a.href = href
  a.download = name
  document.body.append(a)
  a.click()
  a.remove()
  // Some browsers read the blob after click() returns.
  setTimeout(() => URL.revokeObjectURL(href), 10_000)
}

export function isNotFound(err: unknown): boolean {
  return err instanceof ClientResponseError && err.status === 404
}

const ACCESS_LOST = 'Ya no tienes acceso a los gastos de esta casa: te han quitado de la casa o se ha desactivado el módulo.'
// PocketBase's own (English) messages; ours from the expenses hooks are Spanish.
const PB_GENERIC = /^(Failed to|Something went wrong|An error occurred|The request|Invalid|Missing)/

/**
 * Spanish text for an expected expenses error, or null (unexpected →
 * ErrorBoundary). The records API answers 404 both for "gone" and "not
 * allowed" (`notFound` tells which thing); our hooks and /api/m routes
 * answer in Spanish.
 */
export function expensesErrorMessage(err: unknown, opts: { hub?: boolean; notFound?: string } = {}): string | null {
  if (!(err instanceof ClientResponseError)) return null
  if (err.status === 403) return ACCESS_LOST
  if (err.status === 404 && opts.notFound) return opts.notFound
  if (opts.hub) return expectedMessage(err, { hub: true })
  if (err.status === 404) return 'Ya no existe o no tienes permiso para cambiarlo.'
  if (err.status === 400) {
    const message = typeof err.response?.message === 'string' ? err.response.message : ''
    if (message && !PB_GENERIC.test(message)) return message
    const data = err.response?.data ?? {}
    if (data.amount) return 'El importe no es válido.'
    if (data.description) return `La descripción es obligatoria y admite hasta ${MAX_DESCRIPTION} caracteres.`
    if (data.category) return 'Elige una categoría.'
    if (data.date) return 'La fecha no es válida.'
    if (data.name) return `El nombre es obligatorio y admite hasta ${MAX_CATEGORY} caracteres.`
    return 'No se ha podido guardar. Comprueba que Gastos sigue activo e inténtalo de nuevo.'
  }
  return expectedMessage(err)
}

/** Total of the list with one filter, from the month report; null with none or both. */
export function filteredTotal(report: Report | undefined, f: Filters): number | null {
  if (!report || !!f.category === !!f.paidBy) return null
  if (f.category) return report.byCategory.find((c) => c.category === f.category)?.total ?? 0
  if (f.paidBy === UNASSIGNED) return report.unassigned
  return report.byPerson.find((p) => p.user === f.paidBy)?.total ?? 0
}
