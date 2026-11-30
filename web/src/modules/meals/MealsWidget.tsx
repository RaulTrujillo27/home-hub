import { useQuery } from '@tanstack/react-query'
import { ErrorState } from '../../ui/ErrorState'
import { Skeleton } from '../../ui/Skeleton'
import type { WidgetProps } from '../contract'
import { mealsErrorMessage, weekMenuQuery } from './api'
import { todayIn, weekStart } from './days'
import { dishTitle, groupWeek, slotName, SLOTS, useHouseholdZone } from './hooks'
import { MealsLink } from './links'
import { mealsPath, recipePath } from './paths'

const linkCls =
  'flex min-h-11 items-center self-start rounded-xl px-3 font-semibold text-brand-700 outline-none focus-visible:ring-2 focus-visible:ring-brand-600'

/** Panel card "Hoy se come" (D12): today's lunch and dinner in the household zone; each recipe opens. */
export function MealsWidget({ householdId }: WidgetProps) {
  const timeZone = useHouseholdZone(householdId)
  const today = todayIn(timeZone)
  // Same cache as the menu page's current week.
  const q = useQuery(weekMenuQuery(householdId, weekStart(today), timeZone))

  if (q.isPending) return <Skeleton label="Cargando el menú de hoy…" lines={2} />
  if (q.isError) return <ErrorState message={mealsErrorMessage(q.error, { hub: true })} onRetry={() => void q.refetch()} />
  const slots = groupWeek(q.data, timeZone).get(today)

  if (!slots || (!slots.lunch.length && !slots.dinner.length)) {
    return (
      <div className="flex flex-col gap-2">
        <p className="text-slate-600">No hay nada planificado para hoy.</p>
        <MealsLink href={mealsPath(householdId)} className={linkCls}>Planificar</MealsLink>
      </div>
    )
  }

  return (
    <div className="flex flex-col gap-2">
      <p className="font-semibold text-slate-800">Hoy se come</p>
      <div className="grid grid-cols-2 gap-2">
        {SLOTS.map(([slot]) => (
          <div key={slot} className="flex min-w-0 flex-col gap-1">
            <p className="text-sm font-semibold uppercase tracking-wide text-slate-600">{slotName(slot)}</p>
            {slots[slot].length ? (
              <ul aria-label={`${slotName(slot)} de hoy`} className="flex flex-col">
                {slots[slot].map((d) => (
                  <li key={d.id} className="break-words">
                    {d.recipe ? (
                      <MealsLink href={recipePath(householdId, d.recipe)} className="flex min-h-11 items-center font-semibold text-brand-700 outline-none focus-visible:ring-2 focus-visible:ring-brand-600">
                        {dishTitle(d)}
                      </MealsLink>
                    ) : (
                      <span className="flex min-h-11 items-center text-slate-900">{dishTitle(d)}</span>
                    )}
                  </li>
                ))}
              </ul>
            ) : (
              <p className="flex min-h-11 items-center text-sm text-slate-500">Sin planificar</p>
            )}
          </div>
        ))}
      </div>
      <MealsLink href={mealsPath(householdId)} className={linkCls}>Ver menú</MealsLink>
    </div>
  )
}
