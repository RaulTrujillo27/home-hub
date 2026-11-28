import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { ErrorState } from '../../ui/ErrorState'
import { Skeleton } from '../../ui/Skeleton'
import { usePerson, type WidgetProps } from '../contract'
import { BOARD_ID, colorOf, noteErrorMessage, notesQuery, widgetNotes } from './api'

const linkCls =
  'flex min-h-11 items-center self-start rounded-xl px-3 font-semibold text-brand-700 outline-none focus-visible:ring-2 focus-visible:ring-brand-600'

/** Panel card: every pinned note and the 3 newest ones. */
export function BoardWidget({ householdId }: WidgetProps) {
  const q = useQuery(notesQuery(householdId))
  const person = usePerson(householdId)
  const link = { to: '/h/$householdId/$moduleId', params: { householdId, moduleId: BOARD_ID } } as const

  if (q.isPending) return <Skeleton label="Cargando notas…" lines={2} />
  if (q.isError) return <ErrorState message={noteErrorMessage(q.error)} onRetry={() => void q.refetch()} />
  if (!q.data.length) {
    return (
      <div className="flex flex-col gap-1">
        <p className="text-slate-600">Aún no hay notas.</p>
        <Link {...link} className={linkCls}>Escribir una nota</Link>
      </div>
    )
  }
  return (
    <div className="flex flex-col gap-2">
      <ul className="flex flex-col gap-2">
        {widgetNotes(q.data).map((n) => (
          <li key={n.id} className={`rounded-xl border p-3 ${colorOf(n.color).card}`}>
            <p className="line-clamp-3 whitespace-pre-wrap break-words text-slate-900">
              {n.pinned && <span className="sr-only">Fijada: </span>}
              {n.pinned && <span aria-hidden="true">📌 </span>}
              {n.text}
            </p>
            <p className="text-sm text-slate-600">{person(n.author, n.expand?.author?.name).name}</p>
          </li>
        ))}
      </ul>
      <Link {...link} className={linkCls}>Ver el tablón</Link>
    </div>
  )
}
