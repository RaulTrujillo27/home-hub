import { createRoute, type AnyRoute } from '@tanstack/react-router'
import type { HubModule } from '../contract'
import { BOARD_ID } from './api'
import { BoardPage } from './BoardPage'
import { BoardWidget } from './BoardWidget'

/** Tablón: short notes shared by the household (docs/modules/board.md). */
export const boardModule: HubModule = {
  id: BOARD_ID,
  name: 'Tablón',
  icon: '📌',
  description: 'Notas cortas para toda la casa: avisos, recados y recordatorios.',
  dependencies: [],
  routes: (parent: AnyRoute) => [createRoute({ getParentRoute: () => parent, path: '/', component: BoardPage })],
  Widget: BoardWidget,
  navOrder: 10,
}
