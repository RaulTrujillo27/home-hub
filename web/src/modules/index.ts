import { assistantModule } from './assistant/module'
import { boardModule } from './board/module'
import { calendarModule } from './calendar/module'
import { choresModule } from './chores/module'
import { expensesModule } from './expenses/module'
import { mealsModule } from './meals/module'
import { shoppingModule } from './shopping/module'
import type { HubModule } from './contract'

export type { HubModule, WidgetProps } from './contract'

/** Unico punto de registro de modulos del frontend. */
export const modules: HubModule[] = [boardModule, shoppingModule, expensesModule, choresModule, mealsModule, calendarModule, assistantModule]
