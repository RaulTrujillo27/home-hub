import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { ErrorState } from '../../ui/ErrorState'
import { Skeleton } from '../../ui/Skeleton'
import { useMembership, type WidgetProps } from '../contract'
import { agendaQuery, CHORES_ID, choresErrorMessage } from './api'
import { ActionNotice, AgendaRow } from './AgendaParts'
import { todayItems, useChoreActions } from './hooks'
import { peopleOf } from './people'
import { joinList } from './repeat'

const linkCls =
  'flex min-h-11 items-center self-start rounded-xl px-3 font-semibold text-brand-700 outline-none focus-visible:ring-2 focus-visible:ring-brand-600'

/**
 * Panel card (D9): how many are left today (and overdue) and up to 3, yours
 * first, with a direct "Hecho"; then "Y N sin fecha" with up to 3 titles
 * (#150 D6: never counted as today's).
 */
export function ChoresWidget({ householdId }: WidgetProps) {
  const q = useQuery(agendaQuery(householdId))
  const { userId } = useMembership(householdId)
  const actions = useChoreActions(householdId)
  const link = { to: '/h/$householdId/$moduleId', params: { householdId, moduleId: CHORES_ID } } as const

  if (q.isPending) return <Skeleton label="Cargando tareas…" lines={2} />
  if (q.isError) return <ErrorState message={choresErrorMessage(q.error, { hub: true })} onRetry={() => void q.refetch()} />
  const items = todayItems(q.data).filter((i) => i.pending)
  const overdue = items.filter((i) => i.overdue).length
  const mine = (x: Parameters<typeof peopleOf>[0]) => peopleOf(x).includes(userId)
  const mineFirst = [...items.filter(mine), ...items.filter((i) => !mine(i))].slice(0, 3)
  const undated = q.data.undated ?? []
  const undatedTitles = [...undated.filter(mine), ...undated.filter((u) => !mine(u))].map((u) => u.title)
  const shownTitles = undatedTitles.slice(0, 3)
  const more = undatedTitles.length - shownTitles.length

  return (
    <div className="flex flex-col gap-2">
      {items.length === 0 ? (
        <p className="text-slate-600">Nada pendiente hoy.</p>
      ) : (
        <>
          <p className="text-slate-700">
            {`${items.length === 1 ? 'Queda 1' : `Quedan ${items.length}`} para hoy${overdue ? ` (${overdue} ${overdue === 1 ? 'atrasada' : 'atrasadas'})` : ''}.`}
          </p>
          <ul aria-label="Tareas de hoy" className="flex flex-col gap-2">
            {mineFirst.map((i) => (
              <AgendaRow key={`${i.task}-${i.day}`} householdId={householdId} item={i} today={q.data.today} actions={actions} />
            ))}
          </ul>
        </>
      )}
      {undated.length > 0 && (
        <p className="break-words text-slate-700">
          {`Y ${undated.length} sin fecha: ${joinList(more ? [...shownTitles, `${more} más`] : shownTitles)}.`}
        </p>
      )}
      <ActionNotice actions={actions} />
      <Link {...link} className={linkCls}>Ver tareas</Link>
    </div>
  )
}
