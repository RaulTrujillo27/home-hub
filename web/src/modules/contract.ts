// Public contract between the shell and the modules: the manifest type and
// the helpers a module may use. Modules import from here (and from src/ui,
// src/lib), never from another module nor from core internals.
import type { ComponentType } from 'react'
import { useParams, type AnyRoute } from '@tanstack/react-router'

export type WidgetProps = { householdId: string }

export type HubModule = {
  /** Same id as the server module (household_modules.module_id). */
  id: string
  name: string
  /** Emoji shown in the navigation, the panel and the settings catalog. */
  icon: string
  description: string
  /** Ids of modules that must be active too (the server enables them at once, D1). */
  dependencies: string[]
  /**
   * Ids of modules this one uses only where they are active (server
   * OptionalDependencies, #161): enabling this module does not enable them.
   */
  optionalDependencies?: string[]
  /**
   * Child routes of the module's layout at /h/$householdId/<id>, which the
   * shell only renders when the module is active in that household. Use
   * path '/' for the main page.
   */
  routes: (parent: AnyRoute) => AnyRoute[]
  /** Panel card; rendered inside its own error boundary. */
  Widget?: ComponentType<WidgetProps>
  /**
   * Changes of `userId` saved on this device and not yet sent (offline
   * modules). Logout warns before losing them; it then deletes every local
   * database of the user anyway (IndexedDB is wiped on logout).
   */
  pendingChanges?: (userId: string) => Promise<number>
  navOrder: number
}

/** Path segments under /h/$householdId that belong to the core. */
export const RESERVED_MODULE_IDS = ['casa', 'profile']

/**
 * Query key for module data, always under its household so switching
 * household never shows another one's data and a lost household can be
 * dropped from the cache at once: ['household', householdId, moduleId, ...].
 */
export function moduleKey<const T extends readonly unknown[]>(householdId: string, moduleId: string, ...rest: T) {
  return ['household', householdId, moduleId, ...rest] as const
}

/** Activity feed key, to invalidate it after a mutation that records an event. */
export const activityKey = (householdId: string) => ['household', householdId, 'activity'] as const

/** Household of the current page (inside /h/$householdId). */
export function useHouseholdId(): string {
  const { householdId } = useParams({ strict: false })
  if (!householdId) throw new Error('useHouseholdId fuera de /h/$householdId')
  return householdId
}

export { expectedMessage } from '../core/auth/errors'
export { formatDateTime, toIsoUtc } from '../lib/dates'
export { useHousehold, useMembership, usePerson } from '../core/households/hooks'
