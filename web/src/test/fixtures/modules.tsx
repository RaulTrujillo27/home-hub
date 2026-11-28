// Example modules used only by Vitest (never registered in the real app).
/* eslint-disable react-refresh/only-export-components -- test-only fixture, never hot-reloaded */
import type { ReactNode } from 'react'
import { useQuery } from '@tanstack/react-query'
import { createRoute, type AnyRoute } from '@tanstack/react-router'
import { moduleKey, useHouseholdId, type HubModule, type WidgetProps } from '../../modules/contract'

/** Controls what the demo module "fetches" for a household. */
export const demoData = vi.fn(async (householdId: string) => `Dato de ${householdId}`)

function DemoWidget({ householdId }: WidgetProps) {
  const q = useQuery({ queryKey: moduleKey(householdId, 'demo', 'summary'), queryFn: () => demoData(householdId) })
  if (q.isPending) return <p role="status">Cargando demo…</p>
  if (q.isError) return <p role="alert">Error demo</p>
  return <p>{q.data}</p>
}

function DemoPage() {
  const householdId = useHouseholdId()
  return <h1>Página demo de {householdId}</h1>
}

function BrokenWidget(): never {
  throw new Error('widget roto')
}

const page = (component: () => ReactNode) => (parent: AnyRoute) => [createRoute({ getParentRoute: () => parent, path: '/', component })]

export const demoModule: HubModule = {
  id: 'demo',
  name: 'Demo',
  icon: '🧪',
  description: 'Módulo de ejemplo para tests.',
  dependencies: [],
  routes: page(DemoPage),
  Widget: DemoWidget,
  navOrder: 1,
}

export const brokenModule: HubModule = {
  id: 'broken',
  name: 'Roto',
  icon: '💥',
  description: 'Su widget siempre falla.',
  dependencies: [],
  routes: page(() => <h1>Roto</h1>),
  Widget: BrokenWidget,
  navOrder: 2,
}

export const shoppingModule: HubModule = {
  id: 'shopping',
  name: 'Lista de la compra',
  icon: '🛒',
  description: 'Lo que hay que comprar.',
  dependencies: [],
  routes: page(() => <h1>Compra</h1>),
  navOrder: 3,
}

export const mealsModule: HubModule = {
  id: 'meals',
  name: 'Menú',
  icon: '🍽️',
  description: 'El menú de la semana.',
  dependencies: ['shopping'],
  routes: page(() => <h1>Menú</h1>),
  navOrder: 4,
}

export const fixtureModules = [demoModule, brokenModule, shoppingModule, mealsModule]
