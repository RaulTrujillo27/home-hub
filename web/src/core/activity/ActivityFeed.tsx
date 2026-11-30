import { useInfiniteQuery } from '@tanstack/react-query'
import { formatDateTime, toIsoUtc } from '../../lib/dates'
import { modules } from '../../modules/index'
import { Avatar } from '../../ui/Avatar'
import { Button } from '../../ui/Button'
import { EmptyState } from '../../ui/EmptyState'
import { ErrorState } from '../../ui/ErrorState'
import { Skeleton } from '../../ui/Skeleton'
import { expectedMessage } from '../auth/errors'
import { usePerson } from '../households/hooks'
import { activityQuery, eventText } from './api'

/** Activity of the household (D4: every member sees it), dates in the household's time zone. */
export function ActivityFeed({ householdId, timezone }: { householdId: string; timezone: string }) {
  const q = useInfiniteQuery(activityQuery(householdId))
  const person = usePerson(householdId)

  if (q.isPending) return <Skeleton label="Cargando la actividad…" />
  // A failed "Ver más" keeps the loaded pages; only a first-page failure replaces the list.
  if (!q.data) return <ErrorState message={expectedMessage(q.error)} onRetry={() => void q.refetch()} />

  const events = q.data.pages.flatMap((p) => p.items)
  if (!events.length) {
    return (
      <EmptyState icon="🕊️" title="Aún no hay actividad" level={3}>
        Aquí verás lo que pasa en la casa: quién entra, qué se activa y lo que publica cada uno.
      </EmptyState>
    )
  }

  return (
    <div className="flex flex-col gap-3">
      <ul className="flex flex-col gap-2">
        {events.map((e) => {
          // No actor: the platform admin acting from outside the house; the sentence names them.
          const who = e.actor ? person(e.actor, e.expand?.actor?.name) : { name: 'Administrador', color: '' }
          return (
            <li key={e.id} className="flex gap-3 rounded-2xl border border-slate-200 bg-white p-3">
              <Avatar name={who.name} color={who.color} size="sm" />
              <div className="flex min-w-0 flex-1 flex-col">
                {e.actor && <p className="break-words font-semibold">{who.name}</p>}
                <p className="break-words text-slate-700">{eventText(e, modules)}</p>
                <time dateTime={toIsoUtc(e.created)} className="text-sm text-slate-600">{formatDateTime(e.created, timezone)}</time>
              </div>
            </li>
          )
        })}
      </ul>
      {q.isFetchNextPageError && <ErrorState message={expectedMessage(q.error)} />}
      {q.hasNextPage && (
        <Button variant="secondary" onClick={() => void q.fetchNextPage()} disabled={q.isFetchingNextPage}>
          {q.isFetchingNextPage ? 'Cargando…' : 'Ver más'}
        </Button>
      )}
    </div>
  )
}
