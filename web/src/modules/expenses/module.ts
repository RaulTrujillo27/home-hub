import { createRoute, type AnyRoute } from '@tanstack/react-router'
import type { HubModule } from '../contract'
import { EXPENSES_ID } from './api'
import { ExpensesPage } from './ExpensesPage'
import { ExpensesWidget } from './ExpensesWidget'

/** Gastos de la casa: a log and report of what the household spends, no debts (docs/modules/expenses.md). */
export const expensesModule: HubModule = {
  id: EXPENSES_ID,
  name: 'Gastos',
  icon: '💶',
  description: 'Apunta los gastos de la casa y mira cada mes en qué se va el dinero, por categoría y por persona.',
  dependencies: [],
  routes: (parent: AnyRoute) => [createRoute({ getParentRoute: () => parent, path: '/', component: ExpensesPage })],
  Widget: ExpensesWidget,
  navOrder: 20,
}
