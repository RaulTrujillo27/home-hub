import { useState } from 'react'
import { Avatar } from '../../ui/Avatar'
import { Button } from '../../ui/Button'
import { Field } from '../../ui/form'
import { useMembership } from '../contract'
import { choresErrorMessage, isStatus, type AgendaItem } from './api'
import { overdueLabel, relativeDay } from './days'
import { postponeDefault, toDayPhrase, usePersonName, type ChoreActions } from './hooks'
import { peopleOf, whoPhrase } from './people'

/** What just happened (aria-live) with "Deshacer" after a mark (D13), or the expected error. */
export function ActionNotice({ actions }: { actions: ChoreActions }) {
  const n = actions.notice
  return (
    <>
      <div role="status" aria-live="polite">
        {n && !n.error && (
          <div className="flex items-center gap-2 rounded-2xl bg-slate-900 p-2 pl-4 text-white">
            <p className="min-w-0 flex-1">{n.text}</p>
            {n.undo && (
              <Button variant="secondary" disabled={!!actions.busy} onClick={() => actions.undo(n.undo!)}>
                Deshacer
              </Button>
            )}
            <button
              type="button"
              onClick={actions.dismiss}
              aria-label="Cerrar aviso"
              className="flex size-11 shrink-0 items-center justify-center rounded-full outline-none focus-visible:ring-2 focus-visible:ring-white"
            >
              <span aria-hidden="true">✕</span>
            </button>
          </div>
        )}
      </div>
      {n?.error && (
        <div role="alert" className="flex items-center gap-2 rounded-2xl border border-red-200 bg-red-50 p-2 pl-4">
          <p className="min-w-0 flex-1 text-red-800">{n.text}</p>
          <button
            type="button"
            onClick={actions.dismiss}
            aria-label="Cerrar aviso"
            className="flex size-11 shrink-0 items-center justify-center rounded-full text-red-800 outline-none focus-visible:ring-2 focus-visible:ring-brand-600"
          >
            <span aria-hidden="true">✕</span>
          </button>
        </div>
      )}
    </>
  )
}

type RowProps = {
  householdId: string
  item: AgendaItem
  today: string
  actions: ChoreActions
  /** Show who it falls to (not in Por persona, where the section says it). */
  showWho?: boolean
  /** Show the day (Por persona). */
  showDay?: boolean
  onMenu?: (item: AgendaItem) => void
}

/**
 * A vez: icon, title, when and who (color and name of each person), and
 * "Hecho" + menu when it is the pending one. An undated task has no day and
 * no menu (#150 D4).
 */
export function AgendaRow({ householdId, item, today, actions, showWho = true, showDay = false, onMenu }: RowProps) {
  const personName = usePersonName(householdId)
  // "Te toca a ti (y a Ana)", "Le toca a Ana", "Les toca a Ana y Luis" (page and widget alike).
  const { userId } = useMembership(householdId)
  const people = peopleOf(item)
  const busy = actions.busy === item.task
  const when = item.overdue ? overdueLabel(item.day, today) : showDay ? relativeDay(item.day, today) : ''
  return (
    <li className="flex min-h-14 items-center gap-3 rounded-2xl border border-slate-200 bg-white p-3">
      <span aria-hidden="true" className="text-2xl">{item.icon || '🧹'}</span>
      <div className="flex min-w-0 flex-1 flex-col gap-0.5">
        <p className="break-words font-semibold text-slate-900">{item.title}</p>
        {when && <p className={`text-sm first-letter:uppercase ${item.overdue ? 'font-semibold text-red-700' : 'text-slate-600'}`}>{when}</p>}
        {showWho && (
          <p className="flex flex-wrap items-center gap-1.5 text-sm text-slate-700">
            {people.map((id) => {
              const p = personName(id)
              return <Avatar key={id} name={p.name} color={p.color} size="sm" />
            })}
            <span className="min-w-0 break-words">{whoPhrase(people, userId, (id) => personName(id).name)}</span>
          </p>
        )}
      </div>
      {item.pending && (
        <div className="flex shrink-0 items-center gap-1">
          <Button className="px-4" disabled={busy} aria-label={`Hecho: ${item.title}`} onClick={() => actions.mark(item, 'done')}>
            Hecho
          </Button>
          {onMenu && (
            <Button variant="ghost" className="min-w-11 px-2" disabled={busy} aria-label={`Más opciones: ${item.title}`} onClick={() => onMenu(item)}>
              <span aria-hidden="true">⋯</span>
            </Button>
          )}
        </div>
      )}
    </li>
  )
}

type MenuProps = {
  item: AgendaItem
  today: string
  actions: ChoreActions
  onClose: () => void
  onEdit?: () => void
  /** A dated task done once (#173): it can be postponed but not skipped. */
  once?: boolean
}

/** D6: posponer (mañana or a chosen day, up to the next vez: the server checks it) or saltar esta vez (not once, #173). */
export function TaskMenu({ item, today, actions, onClose, onEdit, once = false }: MenuProps) {
  const tomorrow = postponeDefault(item, today)
  const [day, setDay] = useState(tomorrow)
  const [error, setError] = useState<string | null>(null)
  const { postpone } = actions

  const send = (to: string) => {
    setError(null)
    postpone.mutate({ item, to, today }, {
      onSuccess: onClose,
      onError: (err) => {
        // 409/404: the page notice explains it and the list refreshes.
        if (isStatus(err, 409) || isStatus(err, 404)) onClose()
        else setError(choresErrorMessage(err, { hub: true }))
      },
    })
  }

  return (
    <div className="flex flex-col gap-4">
      <p className="text-slate-700">{item.overdue ? overdueLabel(item.day, today) : dueLabel(item.day, today)}</p>
      <Button variant="secondary" disabled={postpone.isPending} onClick={() => send(tomorrow)}>
        {`Posponer ${toDayPhrase(tomorrow, today)}`}
      </Button>
      <div className="flex flex-col gap-2 rounded-2xl border border-slate-200 p-3">
        <Field label="Otro día" type="date" value={day} min={tomorrow} onChange={(e) => setDay(e.target.value)} />
        <Button variant="secondary" disabled={postpone.isPending || !day} onClick={() => send(day)}>
          Posponer a ese día
        </Button>
      </div>
      {error && <p role="alert" className="text-sm font-medium text-red-700">{error}</p>}
      {!once && (
        <Button
          variant="secondary"
          disabled={postpone.isPending}
          onClick={() => {
            actions.mark(item, 'skip')
            onClose()
          }}
        >
          Saltar esta vez
        </Button>
      )}
      {onEdit && (
        <Button variant="secondary" onClick={onEdit}>
          Editar tarea
        </Button>
      )}
      {!once && <p className="text-sm text-slate-600">Saltar cuenta como hecha para esta vez; la próxima le sigue tocando a la misma persona.</p>}
    </div>
  )
}

/** "Toca hoy", "Toca mañana", "Toca el miércoles, 2 de diciembre". */
function dueLabel(day: string, today: string): string {
  const rel = relativeDay(day, today)
  return ['Hoy', 'Mañana', 'Ayer'].includes(rel) ? `Toca ${rel.toLowerCase()}` : `Toca el ${rel}`
}
