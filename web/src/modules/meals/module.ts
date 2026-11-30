import { createRoute, type AnyRoute } from '@tanstack/react-router'
import type { HubModule } from '../contract'
import { MEALS_ID, SHOPPING_MODULE_ID } from './api'
import { MealsWidget } from './MealsWidget'
import { MenuPage } from './MenuPage'
import { RecipePage } from './RecipePage'
import { RecipesPage } from './RecipesPage'

/** Menú y recetas: the household's recipe book, the weekly menu and "mandar a la compra" (docs/modules/meals.md). */
export const mealsModule: HubModule = {
  id: MEALS_ID,
  name: 'Menú y recetas',
  icon: '🍲',
  description: 'Recetario de la casa y menú semanal de comidas y cenas; manda los ingredientes de la semana a la lista de la compra.',
  // Same as the server's Dependencies(): activating meals activates shopping.
  dependencies: [SHOPPING_MODULE_ID],
  routes: (parent: AnyRoute) => [
    createRoute({ getParentRoute: () => parent, path: '/', component: MenuPage }),
    createRoute({ getParentRoute: () => parent, path: 'recipes', component: RecipesPage }),
    createRoute({ getParentRoute: () => parent, path: 'recipes/$recipeId', component: RecipePage }),
  ],
  Widget: MealsWidget,
  navOrder: 40,
}
