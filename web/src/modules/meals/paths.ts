import { useNavigate, useParams } from '@tanstack/react-router'
import { MEALS_ID } from './api'

// The router types module pages only up to /h/$householdId/$moduleId (modules
// are registered generically), so links to this module's own sub-pages
// (recipes, a recipe) are built here and navigate by href.

/** /h/<householdId>/meals[/recipes[/<recipeId>]] */
export function mealsPath(householdId: string, ...rest: string[]): string {
  const tail = rest.map(encodeURIComponent).join('/')
  return `/h/${encodeURIComponent(householdId)}/${MEALS_ID}${tail ? `/${tail}` : ''}`
}

export const recipesPath = (householdId: string) => mealsPath(householdId, 'recipes')
export const recipePath = (householdId: string, recipeId: string) => mealsPath(householdId, 'recipes', recipeId)

/** Id of the recipe of /h/$householdId/meals/recipes/$recipeId. */
export function useRecipeId(): string {
  const params = useParams({ strict: false }) as { recipeId?: string }
  return params.recipeId ?? ''
}

/** Goes to a page of this module (SPA navigation, same history). */
export function useGoTo() {
  const navigate = useNavigate()
  return (href: string, replace = false) => void navigate({ href, replace })
}
