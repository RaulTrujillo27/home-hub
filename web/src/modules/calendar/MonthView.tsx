import { useQuery } from '@tanstack/react-query'
import { Button } from '../../ui/Button'
import { ErrorState } from '../../ui/ErrorState'
import { Skeleton } from '../../ui/Skeleton'
import { calendarErrorMessage, occurrencesQuery, type Occurrence } from './api'
import { dayLabel, monthGrid, monthLabel, monthOf, WEEKDAY_INITIALS, type Month } from './days'
import { groupByDay, useHouseholdZone } from './hooks'
import { useReadOnly } from './offline'
import { ColorDot, OccurrenceRow, ReadOnlyNotice } from './parts'

type Props = {
  householdId: string
  month: Month
  selected: string
  today: string
  onMonth: (delta: number) => void
  onToday: () => void
  onSelect: (day: string) => void
  onOpen: (o: Occurrence) => void
}

const navCls = 'min-w-11 px-3'

/** Six weeks from Monday; up to 3 dots per day + "+N" (with text), and the list of the chosen day. */
export function MonthView({ householdId, month, selected, today, onMonth, onToday, onSelect, onOpen }: Props) {
  const timeZone = useHouseholdZone(householdId)
  const grid = monthGrid(month)
  const from = grid[0]!
  const to = grid[grid.length - 1]!
  const q = useQuery(occurrencesQuery(householdId, from, to))
  const readOnly = useReadOnly(householdId)
  const label = monthLabel(month)

  let content
  if (q.isPending) content = <Skeleton label="Cargando calendario…" lines={4} />
  else if (q.isError) content = <ErrorState message={calendarErrorMessage(q.error, { hub: true })} onRetry={() => void q.refetch()} />
  else {
    const byDay = groupByDay(q.data.items, from, to)
    const list = byDay.get(selected) ?? []
    content = (
      <>
        {readOnly && <ReadOnlyNotice savedAt={q.data.fromDevice ?? q.dataUpdatedAt} />}
        <div aria-hidden="true" className="grid grid-cols-7 text-center text-sm font-semibold text-slate-600">
          {WEEKDAY_INITIALS.map(([initial, name]) => <span key={name}>{initial}</span>)}
        </div>
        <div role="group" aria-label={`Días de ${label}`} className="grid grid-cols-7 gap-0.5">
          {grid.map((day) => {
            const items = byDay.get(day) ?? []
            const n = items.length
            const count = n === 0 ? 'sin eventos' : n === 1 ? '1 evento' : `${n} eventos`
            const inMonth = monthOf(day) === month
            return (
              <button
                key={day}
                type="button"
                aria-pressed={day === selected}
                aria-current={day === today ? 'date' : undefined}
                aria-label={`${dayLabel(day)}: ${count}${day === today ? ' (hoy)' : ''}`}
                onClick={() => onSelect(day)}
                className={`flex min-h-11 flex-col items-center gap-0.5 rounded-xl py-1 outline-none focus-visible:ring-2 focus-visible:ring-brand-600 aria-pressed:bg-brand-600 aria-pressed:text-white ${
                  inMonth ? 'text-slate-900' : 'text-slate-400'
                } ${day === today ? 'font-bold ring-1 ring-brand-600' : ''}`}
              >
                <span className="text-sm">{Number(day.slice(8))}</span>
                <span aria-hidden="true" className="flex h-3 items-center gap-0.5">
                  {items.slice(0, 3).map((o) => <ColorDot key={`${o.event}-${o.day}`} color={o.color} className="size-1.5" />)}
                  {n > 3 && <span className="text-[0.625rem] leading-none">{`+${n - 3}`}</span>}
                </span>
              </button>
            )
          })}
        </div>
        {q.data.truncated && <p className="text-sm text-slate-600">Hay demasiados eventos en este mes; solo se muestran los primeros.</p>}
        <section className="flex flex-col gap-2">
          <h2 className="text-lg font-semibold first-letter:uppercase">{dayLabel(selected)}</h2>
          {list.length ? (
            <ul aria-label={`Eventos del ${dayLabel(selected)}`} className="flex flex-col gap-2">
              {list.map((o) => <OccurrenceRow key={`${o.event}-${o.day}`} occurrence={o} day={selected} timeZone={timeZone} onOpen={onOpen} />)}
            </ul>
          ) : (
            <p className="rounded-2xl border border-dashed border-slate-300 bg-white p-4 text-center text-slate-600">Nada este día</p>
          )}
        </section>
      </>
    )
  }

  return (
    <div className="flex flex-col gap-3">
      <div className="flex items-center gap-1">
        <Button variant="ghost" className={navCls} aria-label="Mes anterior" onClick={() => onMonth(-1)}>
          <span aria-hidden="true">‹</span>
        </Button>
        <h2 className="flex-1 text-center text-lg font-semibold first-letter:uppercase">{label}</h2>
        <Button variant="ghost" className={navCls} aria-label="Mes siguiente" onClick={() => onMonth(1)}>
          <span aria-hidden="true">›</span>
        </Button>
        <Button variant="secondary" className="px-3" onClick={onToday} disabled={month === monthOf(today) && selected === today}>Hoy</Button>
      </div>
      {content}
    </div>
  )
}
