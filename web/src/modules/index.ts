import type { ComponentType } from 'react'
import type { AnyRoute } from '@tanstack/react-router'

export type HubModule = {
  id: string
  name: string
  icon: string
  description: string
  /** ids de otros modulos que deben estar activos */
  dependencies: string[]
  /** montadas bajo /h/:householdId/<id> */
  routes: AnyRoute[]
  /** tarjeta del panel (opcional) */
  Widget?: ComponentType
  navOrder: number
}

/** Unico punto de registro de modulos del frontend. */
export const modules: HubModule[] = []
