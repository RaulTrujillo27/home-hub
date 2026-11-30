import { useState } from 'react'
import { Button } from '../../ui/Button'
import { Sheet } from '../../ui/Sheet'
import { useHouseholdId } from '../contract'
import { ActionNotice } from './AgendaParts'
import { AgendaSection, type AgendaTab } from './AgendaViews'
import { HistoryView } from './HistoryView'
import { useChoreActions } from './hooks'
import { TaskForm } from './TaskForm'
import { TasksView } from './TasksView'
import type { Task } from './api'

type Tab = AgendaTab | 'tasks' | 'history'
const VIEWS: [Tab, string][] = [['today', 'Hoy'], ['week', 'Semana'], ['person', 'Por persona']]
const MANAGE: [Tab, string][] = [['tasks', 'Todas las tareas'], ['history', 'Historial']]

const tabCls =
  'min-h-11 rounded-xl px-2 font-semibold text-slate-700 outline-none focus-visible:ring-2 focus-visible:ring-brand-600 aria-pressed:bg-white aria-pressed:text-brand-700 aria-pressed:shadow'

/** /h/$householdId/chores: Hoy, Semana and Por persona (D8), all the tasks and the history. */
export function ChoresPage() {
  const householdId = useHouseholdId()
  // Remount per household so the tab, the notice and an open sheet never carry over.
  return <ChoresHousehold key={householdId} householdId={householdId} />
}

function ChoresHousehold({ householdId }: { householdId: string }) {
  const [tab, setTab] = useState<Tab>('today')
  const [editing, setEditing] = useState<{ task: Task | null } | null>(null)
  // Polite announcement after saving, pausing or deleting (the Sheet is gone by then).
  const [said, setSaid] = useState('')
  const actions = useChoreActions(householdId)
  const add = () => setEditing({ task: null })

  const tabs = (label: string, list: [Tab, string][], cols: string) => (
    <div role="group" aria-label={label} className={`grid ${cols} gap-1 rounded-2xl bg-slate-100 p-1`}>
      {list.map(([id, text]) => (
        <button key={id} type="button" aria-pressed={tab === id} onClick={() => {
            setTab(id)
            actions.dismiss()
          }}
          className={tabCls}
        >
          {text}
        </button>
      ))}
    </div>
  )

  return (
    <main className="mx-auto flex max-w-md flex-col gap-4 px-4 py-6 pb-24">
      <div className="flex items-center justify-between gap-2">
        <h1 className="text-3xl font-bold tracking-tight">Tareas</h1>
        <Button onClick={add}>Nueva tarea</Button>
      </div>
      <div className="flex flex-col gap-2">
        {tabs('Vista', VIEWS, 'grid-cols-3')}
        {tabs('Gestionar', MANAGE, 'grid-cols-2')}
      </div>
      <ActionNotice actions={actions} />
      {(tab === 'today' || tab === 'week' || tab === 'person') && (
        <AgendaSection householdId={householdId} tab={tab} actions={actions} onAdd={add} onEdit={(task) => setEditing({ task })} />
      )}
      {tab === 'tasks' && <TasksView householdId={householdId} onAdd={add} onEdit={(task) => setEditing({ task })} onSaid={setSaid} />}
      {tab === 'history' && <HistoryView householdId={householdId} actions={actions} />}
      <p role="status" aria-live="polite" className="sr-only">{said}</p>
      {editing && (
        <Sheet open onClose={() => setEditing(null)} title={editing.task ? 'Editar tarea' : 'Nueva tarea'}>
          <TaskForm
            householdId={householdId}
            task={editing.task}
            onCancel={() => setEditing(null)}
            onDone={(text) => {
              setEditing(null)
              setSaid(text)
            }}
          />
        </Sheet>
      )}
    </main>
  )
}
