import { createRoute, type AnyRoute } from '@tanstack/react-router'
import type { HubModule } from '../contract'
import { ASSISTANT_ID, TARGETS } from './api'
import { AssistantPage } from './AssistantPage'
import { AssistantWidget } from './AssistantWidget'

/** Asistente: one sentence becomes proposals for the shopping list, the calendar and the chores (docs/modules/assistant.md). */
export const assistantModule: HubModule = {
  id: ASSISTANT_ID,
  name: 'Asistente',
  icon: '✨',
  description: 'Escribe en una frase lo que hay que apuntar y lo reparte en la compra, el calendario y las tareas; tú revisas antes de guardar.',
  dependencies: [],
  // Same as the server's OptionalDependencies(): it only proposes in the active ones and never activates them.
  optionalDependencies: [...TARGETS],
  routes: (parent: AnyRoute) => [createRoute({ getParentRoute: () => parent, path: '/', component: AssistantPage })],
  Widget: AssistantWidget,
  navOrder: 5,
}
