import { useQuery } from '@tanstack/react-query'
import { getRouteApi, Link, Navigate, useRouterState } from '@tanstack/react-router'
import { ErrorState } from '../../ui/ErrorState'
import { Skeleton } from '../../ui/Skeleton'
import { expectedMessage } from '../auth/errors'
import { LogoutButton } from '../auth/LogoutButton'
import { useSession } from '../auth/session'
import { getLastHousehold, myHouseholdsQuery } from './api'

const route = getRouteApi('/authed/')

/** "/": enters the last valid household (or the only one); otherwise lets the user pick. */
export function SelectorPage() {
  const user = useSession()!
  const { switch: picking } = route.useSearch()
  const q = useQuery(myHouseholdsQuery(user.id))
  // Set when leaving a household the user can no longer see; never says why.
  const noAccess = useRouterState({ select: (s) => s.location.state.notice === 'no-access' })
  const list = q.data ?? []

  if (q.isSuccess && !picking) {
    const last = getLastHousehold()
    const target = list.find((h) => h.id === last) ?? (list.length === 1 ? list[0] : undefined)
    if (target) return <Navigate to="/h/$householdId" params={{ householdId: target.id }} replace />
  }

  return (
    <main className="mx-auto flex min-h-dvh max-w-md flex-col gap-6 px-4 py-8">
      <div className="flex flex-col gap-1">
        <p className="text-sm font-semibold uppercase tracking-wide text-brand-600">Hub Familiar</p>
        {q.isSuccess && (
          <h1 className="text-3xl font-bold tracking-tight">{list.length ? 'Elige una casa' : 'Aún no perteneces a ninguna casa'}</h1>
        )}
        <p className="break-all text-slate-600">Has entrado como {user.name || user.email}</p>
      </div>
      {noAccess && (
        <p role="status" className="rounded-2xl border border-amber-200 bg-amber-50 p-4 text-amber-900">
          No tienes acceso a esa casa o ya no existe.
        </p>
      )}
      {q.isPending && <Skeleton label="Cargando tus casas…" />}
      {q.isError && <ErrorState message={expectedMessage(q.error)} onRetry={() => void q.refetch()} />}
      {q.isSuccess && list.length === 0 && (
        <p className="text-slate-700">Cuando alguien te añada a su casa, aparecerá aquí. Si te han dado un enlace para crear tu casa, ábrelo.</p>
      )}
      {list.length > 0 && (
        <ul className="flex flex-col gap-2">
          {list.map((h) => (
            <li key={h.id}>
              <Link
                to="/h/$householdId"
                params={{ householdId: h.id }}
                className="flex min-h-14 items-center gap-3 rounded-2xl border border-slate-200 bg-white px-4 text-lg font-semibold outline-none focus-visible:ring-2 focus-visible:ring-brand-600"
              >
                <span aria-hidden="true">{h.icon || '🏠'}</span>
                <span className="truncate">{h.name}</span>
              </Link>
            </li>
          ))}
        </ul>
      )}
      {user.platform_role === 'admin' && (
        <Link
          to="/admin"
          className="flex min-h-11 items-center justify-center rounded-xl border border-slate-300 bg-white px-5 font-semibold text-slate-800 outline-none focus-visible:ring-2 focus-visible:ring-brand-600"
        >
          Panel de administración
        </Link>
      )}
      <LogoutButton />
    </main>
  )
}
