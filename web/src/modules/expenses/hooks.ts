import { useCallback } from 'react'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { activityKey, useHousehold, usePerson } from '../contract'
import {
  createCategory, createEntry, deleteCategory, deleteEntry, entriesKey, expensesErrorMessage, expensesKey, isNotFound,
  saveCategoryOrder, updateCategory, updateEntry, type Category, type CategoryDraft, type Entry, type EntryDraft,
} from './api'

export const ENTRY_GONE = 'Este gasto ya no existe.'
export const CATEGORY_GONE = 'Esta categoría ya no existe.'

const throwOnError = (err: Error) => expensesErrorMessage(err) === null

/** Time zone and currency of the household (already loaded by its layout). */
export function useHouseholdMoney(householdId: string) {
  const h = useHousehold(householdId)
  return { timeZone: h?.timezone || 'UTC', currency: h?.currency || 'EUR' }
}

/** Who paid, as shown in the module: nickname, "Sin indicar" or "Antiguo miembro" (D1). */
export function usePayerName(householdId: string) {
  const person = usePerson(householdId)
  return useCallback((userId: string) => (userId ? person(userId, 'Antiguo miembro').name : 'Sin indicar'), [person])
}

/** Create (entry = null) or edit an entry. A 404 means someone deleted it: the list is refreshed. */
export function useSaveEntry(householdId: string, entry: Entry | null) {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (d: EntryDraft) => (entry ? updateEntry(entry.id, d) : createEntry(householdId, d)),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: expensesKey(householdId) })
      // Creating an entry records "expense_created" in the activity feed (D10).
      if (!entry) void qc.invalidateQueries({ queryKey: activityKey(householdId) })
    },
    onError: (err) => {
      if (isNotFound(err)) void qc.invalidateQueries({ queryKey: expensesKey(householdId) })
    },
    throwOnError,
  })
}

export function useDeleteEntry(householdId: string, entry: Entry) {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: () => deleteEntry(entry.id),
    onSuccess: () => qc.invalidateQueries({ queryKey: expensesKey(householdId) }),
    onError: (err) => {
      if (isNotFound(err)) void qc.invalidateQueries({ queryKey: entriesKey(householdId) })
    },
    throwOnError,
  })
}

/** Create a category at the end of the list, or rename / change its icon. */
export function useSaveCategory(householdId: string, category: Category | null, nextOrder: number) {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (d: CategoryDraft) => (category ? updateCategory(category.id, d) : createCategory(householdId, d, nextOrder)),
    // A rename shows up in the list and the report too.
    onSettled: () => qc.invalidateQueries({ queryKey: expensesKey(householdId) }),
    throwOnError,
  })
}

export function useReorderCategories(householdId: string) {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (ordered: Category[]) => saveCategoryOrder(ordered),
    onSettled: () => qc.invalidateQueries({ queryKey: expensesKey(householdId) }),
    throwOnError,
  })
}

export function useDeleteCategory(householdId: string, category: Category) {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (moveTo: string) => deleteCategory(householdId, category.id, moveTo),
    onSettled: () => qc.invalidateQueries({ queryKey: expensesKey(householdId) }),
    throwOnError: (err) => expensesErrorMessage(err, { hub: true }) === null,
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
