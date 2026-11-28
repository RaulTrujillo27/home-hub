import { queryOptions } from '@tanstack/react-query'
import { pb } from '../../lib/pb'
import type { HubModule } from '../../modules/contract'
import { isUnexpected } from '../auth/errors'
import { isGone, keys } from '../households/api'

/** One module of the server catalog with its state in the household. */
export type ModuleItem = { id: string; dependencies: string[]; enabled: boolean; settings: unknown }

const modulesPath = (householdId: string) => `/api/hub/households/${encodeURIComponent(householdId)}/modules`

export const householdModulesQuery = (householdId: string) =>
  queryOptions({
    queryKey: keys.modules(householdId),
    queryFn: async () => (await pb.send<{ items: ModuleItem[] }>(modulesPath(householdId), { method: 'GET', requestKey: null })).items,
    // 403 = not (or no longer) a member: never retried, the layout leaves the household.
    retry: (count, err) => !isGone(err) && isUnexpected(err, { hub: true }) && count < 1,
    throwOnError: (err) => isUnexpected(err, { hub: true }),
  })

/** Owner/platform admin. D1: enabling also enables inactive dependencies. Answers the updated catalog. */
export async function setModuleEnabled(householdId: string, moduleId: string, enabled: boolean) {
  const path = `${modulesPath(householdId)}/${encodeURIComponent(moduleId)}`
  return (await pb.send<{ items: ModuleItem[] }>(path, { method: 'PUT', body: { enabled } })).items
}

/** Modules active in the household that this web knows (no manifest → ignored), in navigation order. */
export function activeModules(items: ModuleItem[] | undefined, manifests: HubModule[]): HubModule[] {
  const on = new Set((items ?? []).filter((i) => i.enabled).map((i) => i.id))
  return manifests.filter((m) => on.has(m.id)).sort((a, b) => a.navOrder - b.navOrder || a.name.localeCompare(b.name, 'es'))
}

/** Settings catalog: server modules with a web manifest, in navigation order. */
export function catalog(items: ModuleItem[], manifests: HubModule[]) {
  return manifests
    .flatMap((module) => {
      const item = items.find((i) => i.id === module.id)
      return item ? [{ module, item }] : []
    })
    .sort((a, b) => a.module.navOrder - b.module.navOrder || a.module.name.localeCompare(b.module.name, 'es'))
}

export const moduleName = (id: string, manifests: HubModule[]) => manifests.find((m) => m.id === id)?.name ?? id

export type TogglePlan =
  | { kind: 'enable'; alsoEnables: string[] }
  | { kind: 'disable' }
  | { kind: 'blocked'; dependents: string[] }

/**
 * What switching `id` will do, as the server does it: enabling also enables
 * every inactive dependency (transitively, D1); disabling is refused while an
 * active module depends on it (D2). Names come from the manifests.
 */
export function togglePlan(id: string, enable: boolean, items: ModuleItem[], manifests: HubModule[]): TogglePlan {
  const byId = new Map(items.map((i) => [i.id, i]))
  if (enable) {
    const missing: string[] = []
    const visit = (moduleId: string) => {
      for (const dep of byId.get(moduleId)?.dependencies ?? []) {
        if (missing.includes(dep) || byId.get(dep)?.enabled) continue
        missing.push(dep)
        visit(dep)
      }
    }
    visit(id)
    return { kind: 'enable', alsoEnables: missing.map((d) => moduleName(d, manifests)) }
  }
  const dependents = items.filter((i) => i.enabled && i.id !== id && i.dependencies.includes(id))
  if (dependents.length) return { kind: 'blocked', dependents: dependents.map((d) => moduleName(d.id, manifests)) }
  return { kind: 'disable' }
}
