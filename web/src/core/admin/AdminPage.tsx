import { useId, useRef, useState, type KeyboardEvent } from 'react'
import { Link, Navigate } from '@tanstack/react-router'
import { LogoutButton } from '../auth/LogoutButton'
import { useSession } from '../auth/session'
import { CodesPanel } from './CodesPanel'
import { HouseholdsPanel } from './HouseholdsPanel'
import { UsersPanel } from './UsersPanel'

const TABS = [
  { id: 'households', label: 'Casas', Panel: HouseholdsPanel },
  { id: 'users', label: 'Usuarios', Panel: UsersPanel },
  { id: 'codes', label: 'Códigos', Panel: CodesPanel },
] as const

const headerLink =
  'flex min-h-11 items-center rounded-xl px-3 font-semibold text-slate-700 outline-none focus-visible:ring-2 focus-visible:ring-brand-600'

/**
 * /admin, platform admin only (the route redirects others; the server enforces
 * it on every call). Panels stay mounted while switching tabs so a one-time
 * link being shared is not lost by accident; leaving the page discards it.
 */
export function AdminPage() {
  const user = useSession()
  const base = useId()
  const [active, setActive] = useState(0)
  const tabs = useRef<(HTMLButtonElement | null)[]>([])

  // Role changed while on the page (the server would refuse anyway).
  if (user?.platform_role !== 'admin') return <Navigate to="/" replace />

  function onKeyDown(e: KeyboardEvent) {
    const last = TABS.length - 1
    const next = { ArrowRight: active === last ? 0 : active + 1, ArrowLeft: active === 0 ? last : active - 1, Home: 0, End: last }[e.key]
    if (next === undefined) return
    e.preventDefault()
    setActive(next)
    tabs.current[next]?.focus()
  }

  return (
    <div className="min-h-dvh bg-slate-50">
      <header className="sticky top-0 z-10 border-b border-slate-200 bg-white">
        <div className="mx-auto flex max-w-md items-center gap-1 px-2 py-1">
          <Link to="/" search={{ switch: true }} className={`${headerLink} min-w-0 flex-1`}>
            <span aria-hidden="true">←&nbsp;</span>Mis casas
          </Link>
          <LogoutButton className="px-3" />
        </div>
      </header>
      <main className="mx-auto flex max-w-md flex-col gap-4 px-4 py-6">
        <h1 className="text-3xl font-bold tracking-tight">Administración</h1>
        <div role="tablist" aria-label="Secciones de administración" onKeyDown={onKeyDown} className="grid grid-cols-3 gap-1 rounded-2xl bg-slate-200 p-1">
          {TABS.map((t, i) => (
            <button
              key={t.id}
              ref={(el) => { tabs.current[i] = el }}
              type="button"
              role="tab"
              id={`${base}-${t.id}-tab`}
              aria-selected={active === i}
              aria-controls={`${base}-${t.id}`}
              tabIndex={active === i ? 0 : -1}
              onClick={() => setActive(i)}
              className={`min-h-11 rounded-xl px-2 font-semibold outline-none focus-visible:ring-2 focus-visible:ring-brand-600 ${
                active === i ? 'bg-white text-slate-900 shadow-sm' : 'text-slate-700'
              }`}
            >
              {t.label}
            </button>
          ))}
        </div>
        {TABS.map(({ id, Panel }, i) => (
          <section key={id} role="tabpanel" id={`${base}-${id}`} aria-labelledby={`${base}-${id}-tab`} hidden={active !== i} tabIndex={0}>
            <Panel />
          </section>
        ))}
      </main>
    </div>
  )
}
