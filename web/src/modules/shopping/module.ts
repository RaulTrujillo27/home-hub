import { createRoute, type AnyRoute } from '@tanstack/react-router'
import type { HubModule } from '../contract'
import { SHOPPING_ID } from './model'
import { pendingChanges } from './registry'
import { ShoppingPage } from './ShoppingPage'
import { ShoppingWidget } from './ShoppingWidget'

/** Lista de la compra: shared lists, offline and live (docs/modules/shopping.md). */
export const shoppingModule: HubModule = {
  id: SHOPPING_ID,
  name: 'Lista de la compra',
  icon: '🛒',
  description: 'Listas compartidas que funcionan sin conexión y se actualizan al momento para toda la casa.',
  dependencies: [],
  routes: (parent: AnyRoute) => [createRoute({ getParentRoute: () => parent, path: '/', component: ShoppingPage })],
  Widget: ShoppingWidget,
  pendingChanges,
  navOrder: 5,
}
