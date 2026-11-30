import { useEffect, useState } from 'react'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { activityKey, useHousehold } from '../contract'
import {
  copyWeek, createDish, createRecipe, deleteDish, deleteRecipe, isStatus, MAX_TAG, MAX_TAGS, mealsErrorMessage, mealsKey, sendToShopping,
  shoppingKey, updateDish, updateRecipe,
  type Dish, type DishDraft, type Ingredient, type IngredientInput, type Recipe, type RecipeDraft, type SendItem, type Slot,
} from './api'
import { localDay } from './days'

export const RECIPE_GONE = 'Esta receta ya no existe.'
export const DISH_GONE = 'Este plato ya no está en el menú.'

const unexpected = (err: Error) => mealsErrorMessage(err) === null
const unexpectedHub = (err: Error) => mealsErrorMessage(err, { hub: true }) === null

/** Time zone of the household (already loaded by its layout). */
export function useHouseholdZone(householdId: string): string {
  return useHousehold(householdId)?.timezone || 'UTC'
}

/** `value` once it has stopped changing for `ms` (search as you type without a request per key). */
export function useDebounced<T>(value: T, ms = 300): T {
  const [settled, setSettled] = useState(value)
  useEffect(() => {
    const t = setTimeout(() => setSettled(value), ms)
    return () => clearTimeout(t)
  }, [value, ms])
  return settled
}

export const SLOTS: [Slot, string][] = [['lunch', 'Comida'], ['dinner', 'Cena']]
export const slotName = (slot: Slot) => (slot === 'lunch' ? 'Comida' : 'Cena')

/** Dishes of each local day and slot, in position order. */
export function groupWeek(dishes: Dish[], timeZone: string): Map<string, Record<Slot, Dish[]>> {
  const byDay = new Map<string, Record<Slot, Dish[]>>()
  for (const d of dishes) {
    const day = localDay(d.day, timeZone)
    let slots = byDay.get(day)
    if (!slots) {
      slots = { lunch: [], dinner: [] }
      byDay.set(day, slots)
    }
    ;(slots[d.slot] ?? slots.lunch).push(d)
  }
  for (const slots of byDay.values()) for (const list of Object.values(slots)) list.sort((a, b) => a.position - b.position)
  return byDay
}

/** What a dish shows: its recipe's title or its text. */
export function dishTitle(d: Dish): string {
  return d.expand?.recipe?.title ?? (d.text || 'Receta')
}

/** Tag as the server keeps it (D9): lower case, single spaces, at most 30 characters. */
export function normalizeTag(tag: string): string {
  return tag.trim().replace(/\s+/g, ' ').toLowerCase().slice(0, MAX_TAG)
}

/** Adds a tag to a list without repeating it and up to the maximum. */
export function addTag(tags: string[], tag: string): string[] {
  const t = normalizeTag(tag)
  if (!t || tags.includes(t) || tags.length >= MAX_TAGS) return tags
  return [...tags, t]
}

/**
 * Ingredient lines of the editor (one per line, D2). A line identical to a
 * saved one keeps its object (and any manual correction); a new or changed
 * line goes as text so the server reads quantity, unit and name again.
 */
export function ingredientInputs(text: string, saved: Ingredient[]): IngredientInput[] {
  const pool = [...saved]
  return text
    .split('\n')
    .map((l) => l.trim().replace(/\s+/g, ' '))
    .filter(Boolean)
    .map((line) => {
      const i = pool.findIndex((s) => s.text === line)
      if (i < 0) return line
      const [kept] = pool.splice(i, 1)
      return kept!
    })
}

/** Create (recipe = null) or edit a recipe. Creating records "recipe_created" in the activity (D13). */
export function useSaveRecipe(householdId: string, recipe: Recipe | null) {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (draft: RecipeDraft) => (recipe ? updateRecipe(recipe.id, draft) : createRecipe(householdId, draft)),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: mealsKey(householdId) })
      if (!recipe) void qc.invalidateQueries({ queryKey: activityKey(householdId) })
    },
    onError: (err) => {
      if (isStatus(err, 404)) void qc.invalidateQueries({ queryKey: mealsKey(householdId) })
    },
    throwOnError: unexpected,
  })
}

/** D14: the server turns its dishes into free text with its title. */
export function useDeleteRecipe(householdId: string) {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (recipeId: string) => deleteRecipe(recipeId),
    // Not awaited: the refetch of the deleted recipe would show "ya no existe" and unmount the sheet before it can go back to the book.
    onSettled: () => void qc.invalidateQueries({ queryKey: mealsKey(householdId) }),
    throwOnError: unexpected,
  })
}

/** Add a dish to a day and slot, or edit one (dish ≠ null). */
export function useSaveDish(householdId: string, dish: Dish | null) {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: ({ day, slot, draft }: { day: string; slot: Slot; draft: DishDraft }) =>
      dish ? updateDish(dish.id, draft) : createDish(householdId, day, slot, draft),
    onSettled: () => qc.invalidateQueries({ queryKey: mealsKey(householdId) }),
    throwOnError: unexpected,
  })
}

export function useDeleteDish(householdId: string) {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (dishId: string) => deleteDish(dishId),
    onSettled: () => qc.invalidateQueries({ queryKey: mealsKey(householdId) }),
    throwOnError: unexpected,
  })
}

/** "Copiar semana anterior" (D8) with the text to announce. */
export function useCopyWeek(householdId: string) {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (week: string) => copyWeek(householdId, week),
    onSuccess: () => qc.invalidateQueries({ queryKey: mealsKey(householdId) }),
    throwOnError: unexpectedHub,
  })
}

export function copiedText(copied: number): string {
  if (copied === 0) return 'No había nada que copiar: la semana anterior está vacía o los huecos ya estaban ocupados.'
  return copied === 1 ? 'Se ha copiado 1 plato de la semana anterior.' : `Se han copiado ${copied} platos de la semana anterior.`
}

/**
 * Sends the checked products to a list. Afterwards the shopping module's
 * cache of this household is refreshed through its public key prefix (never
 * its internals), and the activity feed (shopping records "items_added").
 */
export function useSendToShopping(householdId: string) {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: ({ list, items }: { list: string; items: SendItem[] }) => sendToShopping(householdId, list, items),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: shoppingKey(householdId) })
      void qc.invalidateQueries({ queryKey: activityKey(householdId) })
      void qc.invalidateQueries({ queryKey: mealsKey(householdId) })
    },
    throwOnError: unexpectedHub,
  })
}

export function sentText(added: number, listName: string): string {
  const what = added === 1 ? '1 producto añadido' : `${added} productos añadidos`
  return `${what} a «${listName}».`
}

/** "45 min", "1 h 30 min". */
export function minutesLabel(total: number): string {
  if (total < 60) return `${total} min`
  const h = Math.floor(total / 60)
  const m = total % 60
  return m ? `${h} h ${m} min` : `${h} h`
}

export const servingsLabel = (n: number) => (n === 1 ? '1 ración' : `${n} raciones`)

/** "45 min · 4 raciones". */
export function recipeMeta(r: { total_minutes: number; servings: number }): string {
  return [r.total_minutes ? minutesLabel(r.total_minutes) : '', servingsLabel(r.servings)].filter(Boolean).join(' · ')
}

/** An http/https absolute address (the only kind ever turned into a link). */
export function isWebUrl(value: string): boolean {
  try {
    const u = new URL(value)
    return u.protocol === 'http:' || u.protocol === 'https:'
  } catch {
    return false
  }
}
