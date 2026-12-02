import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Button } from '../../ui/Button'
import { EmptyState } from '../../ui/EmptyState'
import { ErrorState } from '../../ui/ErrorState'
import { Select } from '../../ui/form'
import { Skeleton } from '../../ui/Skeleton'
import { formatDateTime, useMembership, usePerson } from '../contract'
import { choresErrorMessage, historyQuery, laterMarksQuery, tasksQuery, type Completion } from './api'
import { currentMonth, dayLabel, localDay, monthLabel, monthName, shiftMonth } from './days'
import { useHouseholdZone, type ChoreActions } from './hooks'
import { joinList } from './repeat'

type Props = { householdId: string; actions: ChoreActions }

/** Who did what and when, by month in the household zone; "Deshacer" only on each task's last mark (D13). */
export function HistoryView({ householdId, actions }: Props) {
  const timeZone = useHouseholdZone(householdId)
  const now = currentMonth(timeZone)
  const [month, setMonth] = useState(now)
  const [byPerson, setByPerson] = useState('')
  const [byTask, setByTask] = useState('')
  const q = useQuery(historyQuery(householdId, month, timeZone))
  // A past month: a task's last mark may be later (then it is not here).
  const past = month < now
  const later = useQuery({ ...laterMarksQuery(householdId, month, timeZone), enabled: past })
  const tasks = useQuery(tasksQuery(householdId))
  const { members } = useMembership(householdId)
  const person = usePerson(householdId)
  const name = (id: string) => person(id, 'Antiguo miembro').name
  const label = monthLabel(month)

  const all = q.data ?? []
  // Newest first: the first mark of each task is its last one.
  const last = new Set<string>()
  const seen = new Set<string>()
  for (const c of all) {
    if (seen.has(c.task)) continue
    seen.add(c.task)
    if (!past || (later.isSuccess && !later.data.has(c.task))) last.add(c.id)
  }
  const shown = all.filter((c) => (!byPerson || c.done_by === byPerson) && (!byTask || c.task === byTask))
  const icons = new Map((tasks.data ?? []).map((t) => [t.id, t.icon]))
  // Done undated tasks are not in the task list (#150 D5): the filter also offers the tasks of this month's marks.
  const taskOptions = new Map((tasks.data ?? []).map((t) => [t.id, t.title]))
  for (const c of all) if (!taskOptions.has(c.task)) taskOptions.set(c.task, c.task_title)

  return (
    <section aria-label="Historial" className="flex flex-col gap-4">
      <div className="flex items-center justify-between gap-2">
        <Button variant="ghost" className="min-w-11 px-3" onClick={() => setMonth(shiftMonth(month, -1))} aria-label="Mes anterior">
          <span aria-hidden="true">‹</span>
        </Button>
        <h2 className="text-center text-lg font-semibold first-letter:uppercase" aria-live="polite">{label}</h2>
        <Button variant="ghost" className="min-w-11 px-3" disabled={month >= now} onClick={() => setMonth(shiftMonth(month, 1))} aria-label="Mes siguiente">
          <span aria-hidden="true">›</span>
        </Button>
      </div>
      <div className="grid grid-cols-2 gap-2">
        <Select label="Persona" value={byPerson} onChange={(e) => setByPerson(e.target.value)}>
          <option value="">Todas</option>
          {members.data?.map((m) => <option key={m.user} value={m.user}>{person(m.user).name}</option>)}
        </Select>
        <Select label="Tarea" value={byTask} onChange={(e) => setByTask(e.target.value)}>
          <option value="">Todas</option>
          {[...taskOptions].map(([id, title]) => <option key={id} value={id}>{title}</option>)}
        </Select>
      </div>
      {q.isPending && <Skeleton label="Cargando historial…" />}
      {q.isError && <ErrorState message={choresErrorMessage(q.error, { hub: true })} onRetry={() => void q.refetch()} />}
      {q.isSuccess && !all.length && (
        <EmptyState icon="📒" title={`Nada anotado en ${monthName(month)}`}>
          Cuando alguien marque una tarea como hecha o la salte, aparecerá aquí.
        </EmptyState>
      )}
      {q.isSuccess && all.length > 0 && !shown.length && (
        <EmptyState
          icon="🔍"
          title="Nada con estos filtros"
          action={<Button variant="secondary" onClick={() => { setByPerson(''); setByTask('') }}>Quitar filtros</Button>}
        />
      )}
      {shown.length > 0 && (
        <ul aria-label={`Historial de ${label}`} className="flex flex-col gap-2">
          {shown.map((c) => (
            <HistoryRow
              key={c.id}
              mark={c}
              icon={icons.get(c.task) ?? ''}
              timeZone={timeZone}
              name={name}
              canUndo={last.has(c.id)}
              busy={actions.busy === c.task}
              onUndo={() => actions.undo({ task: c.task, completion: c.id, title: c.task_title })}
            />
          ))}
        </ul>
      )}
    </section>
  )
}

type RowProps = {
  mark: Completion
  icon: string
  timeZone: string
  name: (id: string) => string
  canUndo: boolean
  busy: boolean
  onUndo: () => void
}

function HistoryRow({ mark, icon, timeZone, name, canUndo, busy, onUndo }: RowProps) {
  const by = `${mark.kind === 'skipped' ? 'Saltada' : 'Hecha'} por ${name(mark.done_by)}`
  const people = mark.due_to_people?.length ? mark.due_to_people : mark.due_to ? [mark.due_to] : []
  const forWho = !people.length
    ? 'para cualquiera'
    : `${people.length === 1 ? 'le tocaba' : 'les tocaba'} a ${joinList(people.map(name))}`
  // An undated task's mark has no vez (#150).
  const day = mark.due_on ? localDay(mark.due_on, timeZone) : ''
  return (
    <li className="flex min-h-14 items-center gap-3 rounded-2xl border border-slate-200 bg-white p-3">
      <span aria-hidden="true" className="text-2xl">{mark.kind === 'skipped' ? '⏭️' : icon || '✅'}</span>
      <div className="flex min-w-0 flex-1 flex-col gap-0.5">
        <p className="break-words font-semibold text-slate-900">{mark.task_title}</p>
        <p className="text-sm text-slate-700">{`${by} · ${forWho}`}</p>
        <p className="text-sm text-slate-600">{`${formatDateTime(mark.done_at, timeZone)}${day ? ` · vez del ${dayLabel(day)}` : ''}`}</p>
      </div>
      {canUndo && (
        <Button variant="secondary" className="shrink-0 px-3" disabled={busy} aria-label={`Deshacer: ${mark.task_title}`} onClick={onUndo}>
          Deshacer
        </Button>
      )}
    </li>
  )
}
