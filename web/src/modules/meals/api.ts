// Meals API (docs/modules/meals.md): recipes and menu dishes through the
// records API; tags, "copiar semana anterior" and "mandar a la compra"
// through /api/m/meals. The web never reads shopping's collections: lists and
// "ya en la lista" come from the meals preview. Every cache key lives under
// its household.
import { infiniteQueryOptions, queryOptions } from '@tanstack/react-query'
import { ClientResponseError, type RecordModel } from 'pocketbase'
import { pb } from '../../lib/pb'
import { expectedMessage, moduleKey } from '../contract'
import { weekRange } from './days'
import type { Ingredient } from './scale'

export const MEALS_ID = 'meals'
/**
 * Public id of the shopping module (a declared dependency). Only used to
 * refresh its cache after sending products, through the shell's key scheme.
 */
export const SHOPPING_MODULE_ID = 'shopping'

export const MAX_TITLE = 100
export const MAX_SERVINGS = 50
export const MAX_MINUTES = 1440
export const MAX_INGREDIENTS = 100
export const MAX_INGREDIENT = 200
export const MAX_STEPS = 50
export const MAX_STEP = 2000
export const MAX_TAGS = 10
export const MAX_TAG = 30
export const MAX_URL = 2000
export const MAX_DISHES = 4
export const MAX_DISH_TEXT = 60
export const MAX_RANGE_DAYS = 14
export const PAGE_SIZE = 50

export type { Ingredient }

export type Recipe = RecordModel & {
  household: string
  title: string
  servings: number
  total_minutes: number
  ingredients: Ingredient[]
  steps: string[]
  tags: string[]
  source_url: string
  created_by: string
  updated_by: string
}

/** What the recipe book and the dish picker need. */
export type RecipeSummary = Pick<Recipe, 'id' | 'title' | 'servings' | 'total_minutes' | 'tags'>

export type Slot = 'lunch' | 'dinner'

export type Dish = RecordModel & {
  household: string
  day: string
  slot: Slot
  position: number
  recipe: string
  text: string
  servings: number
  expand?: { recipe?: Pick<Recipe, 'id' | 'title' | 'servings'> }
}

export type ListRef = { id: string; name: string; is_default: boolean }

export type ShoppingLine = {
  key: string
  name: string
  quantity: number | null
  unit: string
  note: string
  recipes: string[]
  in_list: boolean
}

export type Preview = { from: string; to: string; list: ListRef | null; lists: ListRef[]; items: ShoppingLine[]; max_items: number }

export const mealsKey = (householdId: string) => moduleKey(householdId, MEALS_ID)
export const recipesKey = (householdId: string) => moduleKey(householdId, MEALS_ID, 'recipes')
export const menuKey = (householdId: string) => moduleKey(householdId, MEALS_ID, 'menu')
export const tagsKey = (householdId: string) => moduleKey(householdId, MEALS_ID, 'tags')
export const previewKey = (householdId: string) => moduleKey(householdId, MEALS_ID, 'preview')
/** Everything of the shopping module in a household (its public cache prefix). */
export const shoppingKey = (householdId: string) => moduleKey(householdId, SHOPPING_MODULE_ID)

const base = (householdId: string) => `/api/m/meals/households/${encodeURIComponent(householdId)}`

// Expected errors (offline, 403…) show at once with their Reintentar; only unexpected ones are retried.
const throwOnError = (err: unknown) => mealsErrorMessage(err, { hub: true }) === null
const retry = (count: number, err: unknown) => throwOnError(err) && count < 1

/** Records filter of the recipe book (D9): title or ingredient, and one tag. */
export function recipesFilter(householdId: string, search: string, tag: string): string {
  let filter = pb.filter('household = {:householdId}', { householdId })
  const q = search.trim()
  if (q) filter += ` && ${pb.filter('(title ~ {:q} || ingredients ~ {:q})', { q })}`
  // Tags are a JSON list of strings: match the quoted tag, not a part of another one.
  if (tag) filter += ` && ${pb.filter('tags ~ {:tag}', { tag: JSON.stringify(tag) })}`
  return filter
}

/** Recipes by title, page by page, with what the cards need. */
export const recipesQuery = (householdId: string, search: string, tag: string) =>
  infiniteQueryOptions({
    queryKey: [...recipesKey(householdId), 'list', search.trim(), tag],
    queryFn: ({ pageParam }) =>
      pb.collection('meals_recipes').getList<RecipeSummary>(pageParam, PAGE_SIZE, {
        filter: recipesFilter(householdId, search, tag),
        sort: 'title,id',
        fields: 'id,title,servings,total_minutes,tags',
        requestKey: null,
      }),
    initialPageParam: 1,
    getNextPageParam: (last) => (last.page < last.totalPages ? last.page + 1 : undefined),
    retry,
    throwOnError,
  })

/** A whole recipe. One of another household answers as missing (404). */
export const recipeQuery = (householdId: string, recipeId: string) =>
  queryOptions({
    queryKey: [...recipesKey(householdId), 'one', recipeId],
    queryFn: async () => {
      const r = await pb.collection('meals_recipes').getOne<Recipe>(recipeId, { requestKey: null })
      if (r.household !== householdId) throw new ClientResponseError({ status: 404, response: { status: 404, message: '', data: {} } })
      return r
    },
    retry,
    throwOnError,
  })

/** How many menu dishes use a recipe (D14, before deleting it). */
export const recipeUsesQuery = (householdId: string, recipeId: string) =>
  queryOptions({
    queryKey: [...menuKey(householdId), 'uses', recipeId],
    queryFn: async () =>
      (
        await pb.collection('meals_menu_entries').getList(1, 1, {
          filter: pb.filter('household = {:householdId} && recipe = {:recipeId}', { householdId, recipeId }),
          fields: 'id',
          requestKey: null,
        })
      ).totalItems,
    staleTime: 0,
    retry,
    throwOnError,
  })

/** Tags used in the household's recipes, most used first (suggestions and filter). */
export const tagsQuery = (householdId: string) =>
  queryOptions({
    queryKey: tagsKey(householdId),
    queryFn: async () => (await pb.send<{ tags: string[] }>(`${base(householdId)}/tags`, { method: 'GET', requestKey: null })).tags,
    retry,
    throwOnError,
  })

/** Dishes of the week starting on `monday` (household zone), with their recipe's title. */
export const weekMenuQuery = (householdId: string, monday: string, timeZone: string) =>
  queryOptions({
    queryKey: [...menuKey(householdId), monday, timeZone],
    queryFn: () => {
      const { start, end } = weekRange(monday, timeZone)
      return pb.collection('meals_menu_entries').getFullList<Dish>({
        filter: pb.filter('household = {:householdId} && day >= {:start} && day < {:end}', { householdId, start, end }),
        sort: 'day,position,id',
        expand: 'recipe',
        fields: 'id,household,day,slot,position,recipe,text,servings,expand.recipe.id,expand.recipe.title,expand.recipe.servings',
        requestKey: null,
      })
    },
    retry,
    throwOnError,
  })

/** Ingredients of a range, aggregated by the server (D3, D4), and the destination list (D5). */
export const previewQuery = (householdId: string, from: string, to: string, list: string) =>
  queryOptions({
    queryKey: [...previewKey(householdId), from, to, list],
    queryFn: () =>
      pb.send<Preview>(`${base(householdId)}/shopping-preview`, { method: 'GET', query: { from, to, list }, requestKey: null }),
    staleTime: 0,
    retry,
    throwOnError,
  })

/** A line as the editor sends it: the text to read again, or the kept object (manual corrections). */
export type IngredientInput = string | Ingredient

export type RecipeDraft = {
  title: string
  servings: number
  total_minutes: number | null
  ingredients: IngredientInput[]
  steps: string[]
  tags: string[]
  source_url: string
}

export function createRecipe(householdId: string, d: RecipeDraft) {
  return pb.collection('meals_recipes').create<Recipe>({ household: householdId, ...d })
}

export function updateRecipe(recipeId: string, d: RecipeDraft) {
  return pb.collection('meals_recipes').update<Recipe>(recipeId, { ...d })
}

export function deleteRecipe(recipeId: string) {
  return pb.collection('meals_recipes').delete(recipeId)
}

/** A dish: a recipe with its servings, or a free text ("Sobras") with optional servings (0 = not said). */
export type DishDraft = { recipe: string; text: string; servings: number }

/** `day` is YYYY-MM-DD of the household; the server keeps it at 12:00 local and picks the position. */
export function createDish(householdId: string, day: string, slot: Slot, d: DishDraft) {
  return pb.collection('meals_menu_entries').create<Dish>({ household: householdId, day, slot, ...d })
}

export function updateDish(dishId: string, d: DishDraft) {
  return pb.collection('meals_menu_entries').update<Dish>(dishId, { ...d })
}

export function deleteDish(dishId: string) {
  return pb.collection('meals_menu_entries').delete(dishId)
}

/** D8: fills only the empty slots of the week of `week` with the previous week's dishes. */
export function copyWeek(householdId: string, week: string) {
  return pb.send<{ copied: number; week: string }>(`${base(householdId)}/menu/copy-week`, { method: 'POST', body: { week }, requestKey: null })
}

export type SendItem = { name: string; quantity: number | null; unit: string; note: string }

export function sendToShopping(householdId: string, list: string, items: SendItem[]) {
  return pb.send<{ added: number; list: ListRef | null }>(`${base(householdId)}/send-to-shopping`, {
    method: 'POST',
    body: { list, items },
    requestKey: null,
  })
}

export function isStatus(err: unknown, status: number): boolean {
  return err instanceof ClientResponseError && err.status === status
}

const ACCESS_LOST = 'Ya no tienes acceso al menú de esta casa: te han quitado de la casa o se ha desactivado el módulo.'
// PocketBase's own (English) messages; ours from the meals hooks are Spanish.
const PB_GENERIC = /^(Failed to|Something went wrong|An error occurred|The request|Invalid|Missing)/

/**
 * Spanish text for an expected meals error, or null (unexpected →
 * ErrorBoundary). The records API answers 404 both for "gone" and "not
 * allowed" (`notFound` tells which thing); our hooks and /api/m routes
 * answer in Spanish.
 */
export function mealsErrorMessage(err: unknown, opts: { hub?: boolean; notFound?: string } = {}): string | null {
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
    if (data.servings) return `Las raciones van de 1 a ${MAX_SERVINGS}.`
    if (data.total_minutes) return `El tiempo va de 0 a ${MAX_MINUTES} minutos.`
    if (data.ingredients) return `Revisa los ingredientes: hasta ${MAX_INGREDIENTS} líneas de ${MAX_INGREDIENT} caracteres.`
    if (data.steps) return `Revisa los pasos: hasta ${MAX_STEPS}, de ${MAX_STEP} caracteres cada uno.`
    if (data.tags) return `Hasta ${MAX_TAGS} etiquetas de ${MAX_TAG} caracteres.`
    if (data.source_url) return 'El enlace de origen no es válido.'
    if (data.recipe) return 'La receta no existe en esta casa.'
    if (data.text) return `Escribe el plato (hasta ${MAX_DISH_TEXT} caracteres).`
    if (data.day || data.slot) return 'El día o la comida no son válidos.'
    return 'No se ha podido guardar. Comprueba que el menú sigue activo e inténtalo de nuevo.'
  }
  return expectedMessage(err)
}
