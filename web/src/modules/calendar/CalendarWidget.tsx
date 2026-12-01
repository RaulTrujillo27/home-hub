import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { Button } from '../../ui/Button'
import { ErrorState } from '../../ui/ErrorState'
import { Skeleton } from '../../ui/Skeleton'
import type { WidgetProps } from '../contract'
import { CALENDAR_ID, calendarErrorMessage, occurrencesQuery } from './api'
import { addDays, localTime, todayIn } from './days'
import { upcoming, useHouseholdZone } from './hooks'
import { NewEventSheet } from './NewEventSheet'
import { useReadOnly } from './offline'
import { ColorDot, ReadOnlyNotice } from './parts'

const linkCls =
  'flex min-h-11 items-center rounded-xl px-3 font-semibold text-brand-700 outline-none focus-visible:ring-2 focus-visible:ring-brand-600'

/** Panel card (spec §7): what is left today and tomorrow (max. 3, all-day first), "Añadir evento" and "Ver calendario". */
export function CalendarWidget({ householdId }: WidgetProps) {
  const timeZone = useHouseholdZone(householdId)
  const today = todayIn(timeZone)
  const q = useQuery(occurrencesQuery(householdId, today, addDays(today, 1)))
  const readOnly = useReadOnly(householdId)
  const [adding, setAdding] = useState(false)
  const [said, setSaid] = useState('')
  const link = { to: '/h/$householdId/$moduleId', params: { householdId, moduleId: CALENDAR_ID } } as const

  if (q.isPending) return <Skeleton label="Cargando calendario…" lines={2} />
  if (q.isError) return <ErrorState message={calendarErrorMessage(q.error, { hub: true })} onRetry={() => void q.refetch()} />
  const items = upcoming(q.data.items, today, new Date())

  return (
    <div className="flex flex-col gap-2">
      {readOnly && <ReadOnlyNotice savedAt={q.data.fromDevice ?? q.dataUpdatedAt} />}
      {items.length === 0 ? (
        <p className="text-slate-600">Nada hoy ni mañana.</p>
      ) : (
        <ul aria-label="Próximos eventos" className="flex flex-col gap-1">
          {items.map(({ occurrence: o, day }) => (
            <li key={`${o.event}-${o.day}`} className="flex min-h-11 items-center gap-2">
              <ColorDot color={o.color} />
              <span className="shrink-0 text-sm text-slate-600">
                {`${day === today ? 'Hoy' : 'Mañana'} · ${o.all_day ? 'Todo el día' : localTime(o.start, timeZone)}`}
              </span>
              <span className="min-w-0 break-words font-semibold text-slate-900">{o.title}</span>
            </li>
          ))}
        </ul>
      )}
      <div className="flex flex-wrap items-center gap-2">
        <Button variant="secondary" disabled={readOnly} onClick={() => {
          setSaid('')
          setAdding(true)
        }}>
          Añadir evento
        </Button>
        <Link {...link} className={linkCls}>Ver calendario</Link>
      </div>
      <p role="status" aria-live="polite" className="sr-only">{said}</p>
      {adding && (
        <NewEventSheet householdId={householdId} day={today} onClose={() => setAdding(false)} onDone={(text) => {
          setAdding(false)
          setSaid(text)
        }} />
      )}
    </div>
  )
}
