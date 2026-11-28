import { useQuery } from '@tanstack/react-query'
import { getRouteApi, Link, Outlet } from '@tanstack/react-router'
import { EmptyState } from '../../ui/EmptyState'
import { ErrorState } from '../../ui/ErrorState'
import { Skeleton } from '../../ui/Skeleton'
import { expectedMessage } from '../auth/errors'
import { householdModulesQuery } from './modules'

const route = getRouteApi('/authed/h/$householdId')
const linkCls =
  'flex min-h-11 items-center justify-center rounded-xl bg-brand-600 px-5 font-semibold text-white outline-none focus-visible:ring-2 focus-visible:ring-brand-600 focus-visible:ring-offset-2'

/** Layout of /h/$householdId/<moduleId>: its pages only render while the module is active there. */
export function ModuleGate({ moduleId }: { moduleId: string }) {
  const { householdId } = route.useParams()
  const q = useQuery(householdModulesQuery(householdId))

  if (q.isPending) return <main className="mx-auto max-w-md px-4 py-6"><Skeleton label="Cargando…" /></main>
  if (q.isError) {
    return (
      <main className="mx-auto max-w-md px-4 py-6">
        <ErrorState message={expectedMessage(q.error, { hub: true })} onRetry={() => void q.refetch()} />
      </main>
    )
  }
  if (!q.data.some((i) => i.id === moduleId && i.enabled)) {
    return (
      <main className="mx-auto max-w-md px-4 py-6">
        <EmptyState icon="🔒" title="Este módulo no está activo en esta casa" level={1}
          action={<Link to="/h/$householdId" params={{ householdId }} className={linkCls}>Volver al panel</Link>}>
          Quien gestiona la casa puede activarlo en «La casa».
        </EmptyState>
      </main>
    )
  }
  return <Outlet />
}
