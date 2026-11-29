import { useQuery } from '@tanstack/react-query'
import { getRouteApi, Link, Outlet } from '@tanstack/react-router'
import { modules } from '../../modules/index'
import { ErrorState } from '../../ui/ErrorState'
import { Skeleton } from '../../ui/Skeleton'
import { expectedMessage } from '../auth/errors'
import { useSession } from '../auth/session'
import { HouseholdNav } from '../shell/HouseholdNav'
import { LeaveHousehold } from '../shell/LeaveHousehold'
import { ProfileMenu } from '../shell/ProfileMenu'
import { activeModules, householdModulesQuery } from '../shell/modules'
import { householdQuery, isGone } from './api'

const route = getRouteApi('/authed/h/$householdId')
const headerLink =
  'flex min-h-11 items-center rounded-xl px-3 font-semibold text-slate-700 outline-none focus-visible:ring-2 focus-visible:ring-brand-600'

/** /h/$householdId: header (household, switch, profile menu), the page and the bottom navigation. */
export function HouseholdLayout() {
  const { householdId } = route.useParams()
  const q = useQuery(householdQuery(householdId))
  const mods = useQuery(householdModulesQuery(householdId))
  const isAdmin = useSession()?.platform_role === 'admin'

  // Removed from the household, deleted, someone else's or an invalid id.
  if (isGone(q.error) || isGone(mods.error)) return <LeaveHousehold householdId={householdId} />

  return (
    <div className="min-h-dvh bg-slate-50 pb-24">
      {/* z-30, above the bottom navigation: the logout confirmation (a Sheet inside the profile menu) must not end up under it. */}
      <header className="sticky top-0 z-30 border-b border-slate-200 bg-white pt-[env(safe-area-inset-top)]">
        <div className="mx-auto flex max-w-md items-center gap-1 px-2 py-1">
          <Link to="/h/$householdId" params={{ householdId }} className={`${headerLink} min-w-0 flex-1 gap-2 text-lg text-slate-900`}>
            <span aria-hidden="true">{q.data?.icon || '🏠'}</span>
            <span className="min-w-0 break-words py-1 leading-tight">{q.data?.name ?? 'Casa'}</span>
          </Link>
          <Link to="/" search={{ switch: true }} className={headerLink} aria-label="Cambiar de casa">
            Cambiar
          </Link>
          {isAdmin && (
            <Link to="/admin" className={headerLink} aria-label="Panel de administración">
              Admin
            </Link>
          )}
          <ProfileMenu householdId={householdId} />
        </div>
      </header>
      {q.isPending && (
        <div className="mx-auto max-w-md p-4">
          <Skeleton label="Cargando la casa…" />
        </div>
      )}
      {q.isError && (
        <div className="mx-auto max-w-md p-4">
          <ErrorState message={expectedMessage(q.error)} onRetry={() => void q.refetch()} />
        </div>
      )}
      {q.isSuccess && (
        <>
          <Outlet />
          <HouseholdNav householdId={householdId} modules={activeModules(mods.data, modules)} />
        </>
      )}
    </div>
  )
}
