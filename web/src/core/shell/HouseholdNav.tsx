import { Link } from '@tanstack/react-router'
import type { HubModule } from '../../modules/contract'

const item =
  'flex min-h-14 min-w-16 flex-1 flex-col items-center justify-center gap-0.5 rounded-xl px-2 text-xs font-medium text-slate-600 outline-none focus-visible:ring-2 focus-visible:ring-brand-600 aria-[current=page]:bg-brand-600/10 aria-[current=page]:text-brand-700'

function Entry({ icon, label }: { icon: string; label: string }) {
  return (
    <>
      <span aria-hidden="true" className="text-xl leading-none">{icon}</span>
      <span className="max-w-20 truncate">{label}</span>
    </>
  )
}

/** Bottom bar: panel, the household's active modules and its settings ("La casa"). */
export function HouseholdNav({ householdId, modules }: { householdId: string; modules: HubModule[] }) {
  const params = { householdId }
  return (
    <nav aria-label="Secciones de la casa" className="fixed inset-x-0 bottom-0 z-20 border-t border-slate-200 bg-white pb-[env(safe-area-inset-bottom)]">
      <div className="mx-auto flex max-w-md gap-1 overflow-x-auto px-2 py-1">
        <Link to="/h/$householdId" params={params} activeOptions={{ exact: true }} aria-label="Panel" className={item}>
          <Entry icon="🏠" label="Panel" />
        </Link>
        {modules.map((m) => (
          <Link key={m.id} to="/h/$householdId/$moduleId" params={{ householdId, moduleId: m.id }} aria-label={m.name} className={item}>
            <Entry icon={m.icon} label={m.name} />
          </Link>
        ))}
        <Link to="/h/$householdId/casa" params={params} aria-label="La casa" className={item}>
          <Entry icon="⚙️" label="La casa" />
        </Link>
      </div>
    </nav>
  )
}
