import { useQuery } from '@tanstack/react-query'
import { getRouteApi, Link, Navigate, Outlet } from '@tanstack/react-router'
import { ErrorNotice, Loading } from '../../ui/states'
import { expectedMessage } from '../auth/errors'
import { LogoutButton } from '../auth/LogoutButton'
import { useSession } from '../auth/session'
import { householdQuery, isGone } from './api'

const route = getRouteApi('/authed/h/$householdId')
const headerLink =
  'flex min-h-11 items-center rounded-xl px-3 font-semibold text-slate-700 outline-none focus-visible:ring-2 focus-visible:ring-brand-600'

/** /h/$householdId: header with the household, switch and logout. */
export function HouseholdLayout() {
  const { householdId } = route.useParams()
  const q = useQuery(householdQuery(householdId))
  const isAdmin = useSession()?.platform_role === 'admin'

  // Removed from the household (or it no longer exists): back to the selector.
  if (isGone(q.error)) return <Navigate to="/" search={{ switch: true }} replace />

  return (
    <div className="min-h-dvh bg-slate-50">
      <header className="sticky top-0 z-10 border-b border-slate-200 bg-white">
        <div className="mx-auto flex max-w-md items-center gap-1 px-2 py-1">
          <Link to="/h/$householdId" params={{ householdId }} className={`${headerLink} min-w-0 flex-1 gap-2 text-lg text-slate-900`}>
            <span aria-hidden="true">{q.data?.icon || '🏠'}</span>
            <span className="truncate">{q.data?.name ?? 'Casa'}</span>
          </Link>
          <Link to="/" search={{ switch: true }} className={headerLink} aria-label="Cambiar de casa">
            Cambiar
          </Link>
          {isAdmin && (
            <Link to="/admin" className={headerLink} aria-label="Panel de administración">
              Admin
            </Link>
          )}
          <LogoutButton className="px-3" />
        </div>
      </header>
      {q.isPending && <Loading label="Cargando la casa…" />}
      {q.isError && (
        <div className="mx-auto max-w-md p-4">
          <ErrorNotice message={expectedMessage(q.error)} onRetry={() => void q.refetch()} />
        </div>
      )}
      {q.isSuccess && <Outlet />}
    </div>
  )
}
