import { useState } from 'react'
import { Button } from '../../ui/Button'
import { Sheet } from '../../ui/Sheet'
import { useHouseholdId } from '../contract'
import { CategoriesView } from './CategoriesView'
import { EntriesView } from './EntriesView'
import { EntryForm } from './EntryForm'
import { useHouseholdMoney } from './hooks'
import { currentMonth } from './period'
import { ReportView } from './ReportView'
import type { Entry } from './api'

type Tab = 'entries' | 'report' | 'categories'
const TABS: [Tab, string][] = [['entries', 'Gastos'], ['report', 'Informe'], ['categories', 'Categorías']]

/** /h/$householdId/expenses: the month's entries, the report and the categories. */
export function ExpensesPage() {
  const householdId = useHouseholdId()
  // Remount per household so month, filters and the open form never carry over.
  return <ExpensesHousehold key={householdId} householdId={householdId} />
}

function ExpensesHousehold({ householdId }: { householdId: string }) {
  const { timeZone } = useHouseholdMoney(householdId)
  const [tab, setTab] = useState<Tab>('entries')
  const [month, setMonth] = useState(() => currentMonth(timeZone))
  const [editing, setEditing] = useState<{ entry: Entry | null } | null>(null)
  // Polite announcement after saving or deleting (the Sheet is gone by then).
  const [said, setSaid] = useState('')
  const add = () => setEditing({ entry: null })

  return (
    <main className="mx-auto flex max-w-md flex-col gap-4 px-4 py-6 pb-24">
      <div className="flex items-center justify-between gap-2">
        <h1 className="text-3xl font-bold tracking-tight">Gastos</h1>
        <Button onClick={add}>Añadir gasto</Button>
      </div>
      <div role="group" aria-label="Sección" className="grid grid-cols-3 gap-1 rounded-2xl bg-slate-100 p-1">
        {TABS.map(([id, label]) => (
          <button
            key={id}
            type="button"
            aria-pressed={tab === id}
            onClick={() => setTab(id)}
            className="min-h-11 rounded-xl px-2 font-semibold text-slate-700 outline-none focus-visible:ring-2 focus-visible:ring-brand-600 aria-pressed:bg-white aria-pressed:text-brand-700 aria-pressed:shadow"
          >
            {label}
          </button>
        ))}
      </div>
      {tab === 'entries' && (
        <EntriesView householdId={householdId} month={month} onMonth={setMonth} onAdd={add} onEdit={(entry) => setEditing({ entry })} />
      )}
      {tab === 'report' && <ReportView householdId={householdId} month={month} onMonth={setMonth} />}
      {tab === 'categories' && <CategoriesView householdId={householdId} onSaid={setSaid} />}
      <p role="status" aria-live="polite" className="sr-only">{said}</p>
      {editing && (
        <Sheet open onClose={() => setEditing(null)} title={editing.entry ? 'Editar gasto' : 'Añadir gasto'}>
          <EntryForm
            householdId={householdId}
            entry={editing.entry}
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
