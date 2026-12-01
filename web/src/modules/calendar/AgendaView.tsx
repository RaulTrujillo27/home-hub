import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Button } from '../../ui/Button'
import { EmptyState } from '../../ui/EmptyState'
import { ErrorState } from '../../ui/ErrorState'
import { Skeleton } from '../../ui/Skeleton'
import { AGENDA_DAYS, calendarErrorMessage, occurrencesQuery, type Occurrence } from './api'
import { addDays, agendaDayLabel, fullDateLabel } from './days'
import { groupByDay, useHouseholdZone } from './hooks'
import { useReadOnly } from './offline'
import { OccurrenceRow, ReadOnlyNotice } from './parts'

type Props = { householdId: string; today: string; onAdd: () => void; onOpen: (o: Occurrence) => void }

/** The next 60 days grouped by household day ("Hoy", "Mañana", "dom 6 dic"), with "Ver más". */
export function AgendaView({ householdId, today, onAdd, onOpen }: Props) {
  const [pages, setPages] = useState(1)
  return (
    <div className="flex flex-col gap-4">
      {Array.from({ length: pages }, (_, i) => (
        <AgendaPage key={i} householdId={householdId} today={today} from={addDays(today, i * AGENDA_DAYS)} first={i === 0}
          last={i === pages - 1} onMore={() => setPages(pages + 1)} onAdd={onAdd} onOpen={onOpen} />
      ))}
    </div>
  )
}

type PageProps = { householdId: string; today: string; from: string; first: boolean; last: boolean; onMore: () => void; onAdd: () => void; onOpen: (o: Occurrence) => void }

function AgendaPage({ householdId, today, from, first, last, onMore, onAdd, onOpen }: PageProps) {
  const timeZone = useHouseholdZone(householdId)
  const to = addDays(from, AGENDA_DAYS - 1)
  const q = useQuery(occurrencesQuery(householdId, from, to))
  const readOnly = useReadOnly(householdId)

  if (q.isPending) return <Skeleton label="Cargando calendario…" lines={first ? 4 : 2} />
  if (q.isError) return <ErrorState message={calendarErrorMessage(q.error, { hub: true })} onRetry={() => void q.refetch()} />
  const days = [...groupByDay(q.data.items, from, to)]
  const more = last && <Button variant="secondary" onClick={onMore}>Ver más</Button>
  const notice = first && readOnly && <ReadOnlyNotice savedAt={q.data.fromDevice ?? q.dataUpdatedAt} />

  if (!days.length) {
    return (
      <>
        {notice}
        {first ? (
          <EmptyState icon="📅" title="No hay nada previsto" action={<Button onClick={onAdd} disabled={readOnly}>Añadir evento</Button>}>
            Apunta citas, cumpleaños y planes de la casa.
          </EmptyState>
        ) : (
          <p className="text-center text-slate-600">{`Nada más hasta el ${fullDateLabel(to)}.`}</p>
        )}
        {more}
      </>
    )
  }

  return (
    <>
      {notice}
      {days.map(([day, items]) => {
        const label = agendaDayLabel(day, today)
        return (
          <section key={day} className="flex flex-col gap-2">
            <h2 className="text-lg font-semibold first-letter:uppercase">{label}</h2>
            <ul aria-label={label} className="flex flex-col gap-2">
              {items.map((o) => <OccurrenceRow key={`${o.event}-${o.day}`} occurrence={o} day={day} timeZone={timeZone} onOpen={onOpen} />)}
            </ul>
          </section>
        )
      })}
      {q.data.truncated && <p className="text-sm text-slate-600">Hay demasiados eventos en este periodo; solo se muestran los primeros.</p>}
      {more}
    </>
  )
}
