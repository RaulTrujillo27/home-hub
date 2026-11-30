import { createRoute, type AnyRoute } from '@tanstack/react-router'
import type { HubModule } from '../contract'
import { CHORES_ID } from './api'
import { ChoresPage } from './ChoresPage'
import { ChoresWidget } from './ChoresWidget'

/** Tareas de la casa: chores that repeat, by turns, with a history (docs/modules/chores.md). */
export const choresModule: HubModule = {
  id: CHORES_ID,
  name: 'Tareas',
  icon: '🧹',
  description: 'Tareas de la casa que se repiten: qué toca hoy y esta semana, a quién por turnos y quién hizo qué.',
  dependencies: [],
  routes: (parent: AnyRoute) => [createRoute({ getParentRoute: () => parent, path: '/', component: ChoresPage })],
  Widget: ChoresWidget,
  navOrder: 30,
}
