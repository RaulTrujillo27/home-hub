import { createRoute, type AnyRoute } from '@tanstack/react-router'
import type { HubModule } from '../contract'
import { CALENDAR_ID } from './api'
import { CalendarPage } from './CalendarPage'
import { CalendarWidget } from './CalendarWidget'

/** Calendario: the household's events, single or repeating, by month and as an agenda (spec #131). */
export const calendarModule: HubModule = {
  id: CALENDAR_ID,
  name: 'Calendario',
  icon: '📅',
  description: 'Citas, cumpleaños y planes de la casa: por mes o como agenda, con eventos que se repiten y quién va.',
  dependencies: [],
  routes: (parent: AnyRoute) => [createRoute({ getParentRoute: () => parent, path: '/', component: CalendarPage })],
  Widget: CalendarWidget,
  navOrder: 50,
}
