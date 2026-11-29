import { useQuery } from '@tanstack/react-query'
import { getRouteApi, Link } from '@tanstack/react-router'
import { modules } from '../../modules/index'
import type { HubModule } from '../../modules/contract'
import { EmptyState } from '../../ui/EmptyState'
import { ErrorState } from '../../ui/ErrorState'
import { Skeleton } from '../../ui/Skeleton'
import { ActivityFeed } from '../activity/ActivityFeed'
import { expectedMessage } from '../auth/errors'
import { InstallNotice } from '../pwa/InstallNotice'
import { useHousehold, useMembership } from '../households/hooks'
import { activeModules, householdModulesQuery } from './modules'
import { WidgetBoundary } from './WidgetBoundary'

const route = getRouteApi('/authed/h/$householdId/')
const primaryLink =
  'flex min-h-11 items-center justify-center rounded-xl bg-brand-600 px-5 font-semibold text-white outline-none focus-visible:ring-2 focus-visible:ring-brand-600 focus-visible:ring-offset-2'

/** /h/$householdId: one widget per active module and the household's activity. */
export function DashboardPage() {
  const { householdId } = route.useParams()
  const household = useHousehold(householdId)!

  return (
    <main className="mx-auto flex max-w-md flex-col gap-6 px-4 py-6">
      <h1 className="text-3xl font-bold tracking-tight">Panel</h1>
      <InstallNotice />
      <Widgets householdId={householdId} />
      <section aria-labelledby="activity-title" className="flex flex-col gap-3">
        <h2 id="activity-title" className="text-lg font-semibold">Actividad</h2>
        <ActivityFeed householdId={householdId} timezone={household.timezone} />
      </section>
    </main>
  )
}

function Widgets({ householdId }: { householdId: string }) {
  const q = useQuery(householdModulesQuery(householdId))
  const { canManage } = useMembership(householdId)

  if (q.isPending) return <Skeleton label="Cargando el panel…" />
  if (q.isError) return <ErrorState message={expectedMessage(q.error, { hub: true })} onRetry={() => void q.refetch()} />

  const active = activeModules(q.data, modules)
  if (!active.length) {
    return canManage ? (
      <EmptyState icon="🧩" title="Aún no hay módulos activos"
        action={<Link to="/h/$householdId/casa" params={{ householdId }} className={primaryLink}>Activar módulos</Link>}>
        Elige qué apps usa esta casa: aparecerán aquí y en la barra de abajo.
      </EmptyState>
    ) : (
      <EmptyState icon="🧩" title="Aún no hay módulos activos">
        Cuando quien gestiona la casa active módulos, aparecerán aquí.
      </EmptyState>
    )
  }
  return (
    <div className="flex flex-col gap-4">
      {active.map((m) => (m.Widget ? <WidgetCard key={m.id} module={m} householdId={householdId} /> : null))}
    </div>
  )
}

function WidgetCard({ module: m, householdId }: { module: HubModule; householdId: string }) {
  const Widget = m.Widget!
  const titleId = `widget-${m.id}`
  return (
    <section aria-labelledby={titleId} className="flex flex-col gap-3 rounded-2xl border border-slate-200 bg-white p-4">
      <h2 id={titleId} className="flex items-center gap-2 text-lg font-semibold">
        <span aria-hidden="true">{m.icon}</span>
        {m.name}
      </h2>
      <WidgetBoundary name={m.name}>
        <Widget householdId={householdId} />
      </WidgetBoundary>
    </section>
  )
}
