import { useQuery } from '@tanstack/react-query'
import { Button } from '../../ui/Button'
import { EmptyState } from '../../ui/EmptyState'
import { ErrorState } from '../../ui/ErrorState'
import { Skeleton } from '../../ui/Skeleton'
import { usePerson } from '../contract'
import { choresErrorMessage, tasksQuery, type Task } from './api'
import { localDay, onceSummary, todayIn } from './days'
import { useHouseholdZone, useSetPaused } from './hooks'
import { peopleOf } from './people'
import { joinList, repeatSummary } from './repeat'

type Props = { householdId: string; onAdd: () => void; onEdit: (task: Task) => void; onSaid: (text: string) => void }

/** Every task (paused ones too, D12; not the undated ones already done, #150 D5) to edit, pause/resume or delete. */
export function TasksView({ householdId, onAdd, onEdit, onSaid }: Props) {
  const q = useQuery(tasksQuery(householdId))
  const person = usePerson(householdId)
  const pause = useSetPaused(householdId)
  const name = (id: string) => person(id, 'Antiguo miembro').name
  const timeZone = useHouseholdZone(householdId)
  const today = todayIn(timeZone)
  // A task done once says its day, or that it is overdue (#173).
  const summary = (t: Task) => (t.repeat === 'once' ? onceSummary(t.due_on ? localDay(t.due_on, timeZone) : '', today) : repeatSummary(t))

  function who(t: Task): string {
    const people = peopleOf(t)
    if (t.assign_mode === 'fixed' && people.length) return joinList(people.map(name))
    if (t.assign_mode === 'rotation' && t.rotation.length) return `Turnos: ${t.rotation.map(name).join(', ')}`
    return 'Cualquiera'
  }

  function toggle(task: Task) {
    const paused = !task.paused
    pause.mutate({ task, paused }, { onSuccess: () => onSaid(paused ? `«${task.title}» en pausa.` : `«${task.title}» reanudada.`) })
  }

  if (q.isPending) return <Skeleton label="Cargando tareas…" />
  if (q.isError) return <ErrorState message={choresErrorMessage(q.error, { hub: true })} onRetry={() => void q.refetch()} />
  if (!q.data.length) {
    return (
      <EmptyState icon="🧹" title="Aún no hay tareas" action={<Button onClick={onAdd}>Crear la primera</Button>}>
        Apunta lo que hay que hacer en casa, cada cuánto y a quién le toca.
      </EmptyState>
    )
  }
  return (
    <section className="flex flex-col gap-2">
      {pause.error && <p role="alert" className="text-sm font-medium text-red-700">{choresErrorMessage(pause.error, { notFound: 'Esta tarea ya no existe.' })}</p>}
      <ul aria-label="Todas las tareas" className="flex flex-col gap-2">
        {q.data.map((t) => (
          <li key={t.id} className={`flex min-h-14 items-center gap-2 rounded-2xl border border-slate-200 p-2 ${t.paused ? 'bg-slate-50' : 'bg-white'}`}>
            <button
              type="button"
              onClick={() => onEdit(t)}
              aria-label={`Editar ${t.title}`}
              className="flex min-h-11 min-w-0 flex-1 items-center gap-3 rounded-xl p-1 text-left outline-none focus-visible:ring-2 focus-visible:ring-brand-600 active:bg-slate-50"
            >
              <span aria-hidden="true" className="text-2xl">{t.icon || '🧹'}</span>
              <span className="flex min-w-0 flex-1 flex-col">
                <span className="break-words font-semibold text-slate-900">{t.title}</span>
                <span className="text-sm text-slate-600">{`${summary(t)} · ${who(t)}`}</span>
                {t.paused && <span className="text-sm font-semibold text-amber-800">En pausa</span>}
              </span>
            </button>
            <Button
              variant="secondary"
              className="shrink-0 px-3"
              disabled={pause.isPending && pause.variables?.task.id === t.id}
              aria-label={`${t.paused ? 'Reanudar' : 'Pausar'} ${t.title}`}
              onClick={() => toggle(t)}
            >
              {t.paused ? 'Reanudar' : 'Pausar'}
            </Button>
          </li>
        ))}
      </ul>
    </section>
  )
}
