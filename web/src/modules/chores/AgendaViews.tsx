import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Avatar } from '../../ui/Avatar'
import { Button } from '../../ui/Button'
import { EmptyState } from '../../ui/EmptyState'
import { ErrorState } from '../../ui/ErrorState'
import { Sheet } from '../../ui/Sheet'
import { Skeleton } from '../../ui/Skeleton'
import { useMembership } from '../contract'
import { agendaQuery, choresErrorMessage, tasksQuery, type Agenda, type AgendaItem, type Task } from './api'
import { AgendaRow, TaskMenu } from './AgendaParts'
import { addDays, relativeDay } from './days'
import { todayItems, undatedItems, usePersonName, type ChoreActions } from './hooks'
import { peopleOf } from './people'

export type AgendaTab = 'today' | 'week' | 'person'

type Props = { householdId: string; tab: AgendaTab; actions: ChoreActions; onAdd: () => void; onEdit: (task: Task) => void }

/** Hoy / Semana / Por persona (D8): all from the agenda; the web never computes repetitions. */
export function AgendaSection({ householdId, tab, actions, onAdd, onEdit }: Props) {
  const agenda = useQuery(agendaQuery(householdId))
  const tasks = useQuery(tasksQuery(householdId))
  const [menu, setMenu] = useState<AgendaItem | null>(null)

  if (agenda.isPending) return <Skeleton label="Cargando tareas…" />
  if (agenda.isError) return <ErrorState message={choresErrorMessage(agenda.error, { hub: true })} onRetry={() => void agenda.refetch()} />
  const a = agenda.data
  const menuTask = menu ? tasks.data?.find((t) => t.id === menu.task) : undefined
  const rowProps = { householdId, today: a.today, actions, onMenu: setMenu }

  // No task at all (paused ones count): invite to create the first one.
  if (!a.items.length && !a.undated?.length && tasks.isSuccess && !tasks.data.length) {
    return (
      <EmptyState icon="🧹" title="Aún no hay tareas" action={<Button onClick={onAdd}>Crear la primera</Button>}>
        Apunta lo que hay que hacer en casa, cada cuánto y a quién le toca.
      </EmptyState>
    )
  }

  return (
    <>
      {tab === 'today' && <TodayList agenda={a} rowProps={rowProps} />}
      {tab === 'week' && <WeekList agenda={a} rowProps={rowProps} />}
      {tab === 'person' && <PersonList householdId={householdId} agenda={a} rowProps={rowProps} />}
      {menu && (
        <Sheet open onClose={() => setMenu(null)} title={menu.title}>
          <TaskMenu
            item={menu}
            today={a.today}
            actions={actions}
            onClose={() => setMenu(null)}
            onEdit={menuTask ? () => { setMenu(null); onEdit(menuTask) } : undefined}
            once={menuTask?.repeat === 'once'}
          />
        </Sheet>
      )}
    </>
  )
}

type RowProps = { householdId: string; today: string; actions: ChoreActions; onMenu: (item: AgendaItem) => void }
const rowKey = (i: AgendaItem) => `${i.task}-${i.day}`

/** Overdue and today's, then the undated ones in their own block (#150 D6). */
function TodayList({ agenda, rowProps }: { agenda: Agenda; rowProps: RowProps }) {
  const items = todayItems(agenda)
  const undated = undatedItems(agenda)
  return (
    <div className="flex flex-col gap-4">
      {items.length ? (
        <ul aria-label="Tareas de hoy" className="flex flex-col gap-2">
          {items.map((i) => <AgendaRow key={rowKey(i)} item={i} {...rowProps} />)}
        </ul>
      ) : (
        <EmptyState icon="🎉" title="No hay tareas para hoy">
          Mira la semana para ver lo que viene.
        </EmptyState>
      )}
      {undated.length > 0 && (
        <section aria-labelledby="chores-undated" className="flex flex-col gap-2">
          <h2 id="chores-undated" className="text-lg font-semibold">Sin fecha</h2>
          <ul aria-label="Tareas sin fecha" className="flex flex-col gap-2">
            {/* Only "Hecho": undated tasks are never skipped or postponed (#150 D4). */}
            {undated.map((i) => <AgendaRow key={rowKey(i)} item={i} {...rowProps} onMenu={undefined} />)}
          </ul>
        </section>
      )}
    </div>
  )
}

/** The 7 days of the agenda, each with its veces (overdue ones under today). */
function WeekList({ agenda, rowProps }: { agenda: Agenda; rowProps: RowProps }) {
  const days: string[] = []
  for (let d = agenda.from; d <= agenda.to && days.length < 31; d = addDays(d, 1)) days.push(d)
  return (
    <div className="flex flex-col gap-4">
      {days.map((day) => {
        const items = day === agenda.today ? todayItems(agenda) : agenda.items.filter((i) => i.day === day && !i.overdue)
        const id = `chores-day-${day}`
        return (
          <section key={day} aria-labelledby={id} className="flex flex-col gap-2">
            <h2 id={id} className="text-sm font-semibold text-slate-600 first-letter:uppercase">{relativeDay(day, agenda.today)}</h2>
            {items.length ? (
              <ul className="flex flex-col gap-2">
                {items.map((i) => <AgendaRow key={rowKey(i)} item={i} {...rowProps} />)}
              </ul>
            ) : (
              <p className="text-sm text-slate-500">Nada previsto</p>
            )}
          </section>
        )
      })}
    </div>
  )
}

/**
 * What falls to each member this week (color and name), former members, and
 * "Para cualquiera" apart. A vez of several people shows under each of them;
 * undated tasks only as a count (#150 D6).
 */
function PersonList({ householdId, agenda, rowProps }: { householdId: string; agenda: Agenda; rowProps: RowProps }) {
  const { members } = useMembership(householdId)
  const personName = usePersonName(householdId)
  const ids = (members.data ?? []).map((m) => m.user)
  const undated = agenda.undated ?? []
  const former = [...new Set([...agenda.items, ...undated].flatMap(peopleOf).filter((u) => !ids.includes(u)))]
  const groups = [...ids, ...former, '']
  const isFor = (user: string) => (x: { assignee: string; assignees?: string[] }) => {
    const people = peopleOf(x)
    return user ? people.includes(user) : !people.length
  }
  return (
    <div className="flex flex-col gap-4">
      {groups.map((user) => {
        const items = agenda.items.filter(isFor(user))
        const noDate = undated.filter(isFor(user)).length
        if (!user && !items.length && !noDate) return null
        const who = personName(user)
        const id = `chores-person-${user || 'anyone'}`
        return (
          <section key={user || 'anyone'} aria-labelledby={id} className="flex flex-col gap-2">
            <h2 id={id} className="flex flex-wrap items-center gap-x-2 text-lg font-semibold">
              {user ? <Avatar name={who.name} color={who.color} size="sm" /> : <span aria-hidden="true">🙌</span>}
              <span className="min-w-0 break-words">{user ? who.name : 'Para cualquiera'}</span>
              <span className="whitespace-nowrap text-sm font-normal text-slate-600">{`· ${items.length} esta semana`}</span>
              {noDate > 0 && <span className="whitespace-nowrap text-sm font-normal text-slate-600">{`· ${noDate} sin fecha`}</span>}
            </h2>
            {items.length ? (
              <ul className="flex flex-col gap-2">
                {items.map((i) => <AgendaRow key={rowKey(i)} item={i} showWho={false} showDay {...rowProps} />)}
              </ul>
            ) : (
              <p className="text-sm text-slate-500">Nada esta semana</p>
            )}
          </section>
        )
      })}
    </div>
  )
}
