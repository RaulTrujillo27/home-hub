import { useState } from 'react'
import { Button } from '../../ui/Button'
import { useHouseholdId } from '../contract'
import type { Occurrence } from './api'
import { AgendaView } from './AgendaView'
import { monthOf, shiftMonth, todayIn } from './days'
import { NewEventSheet } from './NewEventSheet'
import { EventDetail } from './EventDetail'
import { useHouseholdZone } from './hooks'
import { MonthView } from './MonthView'
import { useReadOnly } from './offline'

type View = 'month' | 'agenda'
const VIEWS: [View, string][] = [['month', 'Mes'], ['agenda', 'Agenda']]

const tabCls =
  'min-h-11 rounded-xl px-2 font-semibold text-slate-700 outline-none focus-visible:ring-2 focus-visible:ring-brand-600 aria-pressed:bg-white aria-pressed:text-brand-700 aria-pressed:shadow'

/** /h/$householdId/calendar: Mes and Agenda, the detail and the editor (spec #131 §6). */
export function CalendarPage() {
  const householdId = useHouseholdId()
  // Remount per household so the month, the selection and an open sheet never carry over.
  return <CalendarHousehold key={householdId} householdId={householdId} />
}

type Open = { kind: 'new'; day: string } | { kind: 'detail'; occurrence: Occurrence }

function CalendarHousehold({ householdId }: { householdId: string }) {
  const timeZone = useHouseholdZone(householdId)
  const today = todayIn(timeZone)
  const [view, setView] = useState<View>('month')
  const [month, setMonth] = useState(monthOf(today))
  const [selected, setSelected] = useState(today)
  const [open, setOpen] = useState<Open | null>(null)
  const readOnly = useReadOnly(householdId)
  // Polite announcement after saving or deleting (the sheet is gone by then).
  const [said, setSaid] = useState('')

  const done = (text: string) => {
    setOpen(null)
    setSaid(text)
  }
  const add = (day: string) => {
    setSaid('')
    setOpen({ kind: 'new', day })
  }
  const openDetail = (occurrence: Occurrence) => setOpen({ kind: 'detail', occurrence })

  function goMonth(delta: number) {
    const next = shiftMonth(month, delta)
    setMonth(next)
    setSelected(next === monthOf(today) ? today : `${next}-01`)
  }

  return (
    <main className="mx-auto flex max-w-md flex-col gap-4 px-4 py-6 pb-24">
      <div className="flex items-center justify-between gap-2">
        <h1 className="text-3xl font-bold tracking-tight">Calendario</h1>
        <Button disabled={readOnly} onClick={() => add(view === 'month' ? selected : today)}>Nuevo evento</Button>
      </div>
      <div role="group" aria-label="Vista" className="grid grid-cols-2 gap-1 rounded-2xl bg-slate-100 p-1">
        {VIEWS.map(([id, text]) => (
          <button key={id} type="button" aria-pressed={view === id} onClick={() => setView(id)} className={tabCls}>
            {text}
          </button>
        ))}
      </div>
      {view === 'month' ? (
        <MonthView
          householdId={householdId}
          month={month}
          selected={selected}
          today={today}
          onMonth={goMonth}
          onToday={() => {
            setMonth(monthOf(today))
            setSelected(today)
          }}
          onSelect={(day) => {
            setSelected(day)
            if (monthOf(day) !== month) setMonth(monthOf(day))
          }}
          onOpen={openDetail}
        />
      ) : (
        <AgendaView householdId={householdId} today={today} onAdd={() => add(today)} onOpen={openDetail} />
      )}
      <p role="status" aria-live="polite" className="sr-only">{said}</p>
      {open?.kind === 'new' && <NewEventSheet householdId={householdId} day={open.day} onClose={() => setOpen(null)} onDone={done} />}
      {open?.kind === 'detail' && <EventDetail householdId={householdId} occurrence={open.occurrence} onClose={() => setOpen(null)} onDone={done} />}
    </main>
  )
}
