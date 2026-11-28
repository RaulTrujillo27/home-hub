import { boardModule } from './board/module'
import type { HubModule } from './contract'

export type { HubModule, WidgetProps } from './contract'

/** Unico punto de registro de modulos del frontend. */
export const modules: HubModule[] = [boardModule]
