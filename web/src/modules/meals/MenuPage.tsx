import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Button } from '../../ui/Button'
import { ErrorState } from '../../ui/ErrorState'
import { Sheet } from '../../ui/Sheet'
import { Skeleton } from '../../ui/Skeleton'
import { useHouseholdId } from '../contract'
import { MAX_DISHES, mealsErrorMessage, weekMenuQuery, type Dish, type Slot } from './api'
import { addDays, dayLabel, todayIn, weekDays, weekdayName, weekLabel, weekStart } from './days'
import { DishForm } from './DishForm'
import { copiedText, dishTitle, groupWeek, servingsLabel, slotName, SLOTS, useCopyWeek, useHouseholdZone } from './hooks'
import { MealsLink, SectionNav } from './links'
import { NoticeBar, type Notice } from './parts'
import { recipePath } from './paths'
import { ShoppingSheet } from './ShoppingSheet'

const arrowCls =
  'flex size-11 shrink-0 items-center justify-center rounded-full text-2xl text-slate-700 outline-none focus-visible:ring-2 focus-visible:ring-brand-600 active:bg-slate-100'

type Editing = { day: string; slot: Slot; dish: Dish | null }

/** /h/$householdId/meals: the weekly menu (D7), "Copiar semana anterior" (D8) and "Mandar a la compra" (D4, D5). */
export function MenuPage() {
  const householdId = useHouseholdId()
  // Remount per household so the week, the notice and an open sheet never carry over.
  return <MenuHousehold key={householdId} householdId={householdId} />
}

function MenuHousehold({ householdId }: { householdId: string }) {
  const timeZone = useHouseholdZone(householdId)
  const today = todayIn(timeZone)
  const thisWeek = weekStart(today)
  const [monday, setMonday] = useState(thisWeek)
  const [editing, setEditing] = useState<Editing | null>(null)
  const [sending, setSending] = useState(false)
  const [notice, setNotice] = useState<Notice | null>(null)
  const copy = useCopyWeek(householdId)

  function copyPrevious() {
    setNotice(null)
    copy.mutate(monday, {
      onSuccess: (res) => setNotice({ text: copiedText(res.copied) }),
      onError: (err) => {
        const text = mealsErrorMessage(err, { hub: true })
        if (text) setNotice({ text, error: true })
      },
    })
  }

  const done = (text: string) => {
    setEditing(null)
    setSending(false)
    setNotice({ text })
  }

  return (
    <main className="mx-auto flex max-w-md flex-col gap-4 px-4 py-6 pb-24">
      <h1 className="text-3xl font-bold tracking-tight">Menú</h1>
      <SectionNav householdId={householdId} current="menu" />
      <div className="flex items-center justify-between gap-2">
        <button type="button" className={arrowCls} aria-label="Semana anterior" onClick={() => setMonday(addDays(monday, -7))}>
          <span aria-hidden="true">‹</span>
        </button>
        <div className="flex flex-col items-center">
          <p aria-live="polite" className="text-lg font-semibold">{weekLabel(monday)}</p>
          {monday !== thisWeek && (
            <button type="button" onClick={() => setMonday(thisWeek)} className="min-h-11 rounded-xl px-3 font-semibold text-brand-700 outline-none focus-visible:ring-2 focus-visible:ring-brand-600">
              Ir a esta semana
            </button>
          )}
        </div>
        <button type="button" className={arrowCls} aria-label="Semana siguiente" onClick={() => setMonday(addDays(monday, 7))}>
          <span aria-hidden="true">›</span>
        </button>
      </div>
      <div className="grid grid-cols-2 gap-2">
        <Button variant="secondary" className="px-2" disabled={copy.isPending} onClick={copyPrevious}>
          {copy.isPending ? 'Copiando…' : 'Copiar semana anterior'}
        </Button>
        <Button className="px-2" onClick={() => setSending(true)}>Mandar a la compra</Button>
      </div>
      <NoticeBar notice={notice} onDismiss={() => setNotice(null)} />
      <WeekView householdId={householdId} monday={monday} today={today} onEdit={setEditing} />

      {editing && (
        <Sheet open onClose={() => setEditing(null)} title={editing.dish ? 'Editar plato' : 'Añadir plato'}>
          <DishForm
            householdId={householdId}
            dish={editing.dish}
            place={{ day: editing.day, slot: editing.slot }}
            onCancel={() => setEditing(null)}
            onDone={done}
          />
        </Sheet>
      )}
      {sending && (
        <Sheet open onClose={() => setSending(false)} title="Mandar a la compra">
          <ShoppingSheet householdId={householdId} from={monday} to={addDays(monday, 6)} onCancel={() => setSending(false)} onDone={done} />
        </Sheet>
      )}
    </main>
  )
}

type WeekProps = { householdId: string; monday: string; today: string; onEdit: (e: Editing) => void }

function WeekView({ householdId, monday, today, onEdit }: WeekProps) {
  const timeZone = useHouseholdZone(householdId)
  const q = useQuery(weekMenuQuery(householdId, monday, timeZone))

  if (q.isPending) return <Skeleton label="Cargando el menú…" />
  if (q.isError) return <ErrorState message={mealsErrorMessage(q.error, { hub: true })} onRetry={() => void q.refetch()} />
  const byDay = groupWeek(q.data, timeZone)

  return (
    <div className="flex flex-col gap-3">
      {!q.data.length && (
        <p className="rounded-2xl border border-dashed border-slate-300 bg-white p-4 text-slate-700">
          Aún no hay nada planificado esta semana. Añade platos a cada día o copia la semana anterior.
        </p>
      )}
      {weekDays(monday).map((day) => {
        const headingId = `meals-day-${day}`
        const slots = byDay.get(day) ?? { lunch: [], dinner: [] }
        return (
          <section key={day} aria-labelledby={headingId} className={`flex flex-col gap-2 rounded-2xl border bg-white p-3 ${day === today ? 'border-brand-600' : 'border-slate-200'}`}>
            <h2 id={headingId} className="flex items-center gap-2 font-semibold">
              {dayLabel(day)}
              {day === today && <span className="rounded-full bg-teal-50 px-2 text-sm text-brand-700">Hoy</span>}
            </h2>
            <div className="grid grid-cols-2 gap-2">
              {SLOTS.map(([slot]) => (
                <SlotCell key={slot} householdId={householdId} day={day} slot={slot} dishes={slots[slot]} onEdit={onEdit} />
              ))}
            </div>
          </section>
        )
      })}
    </div>
  )
}

type SlotProps = { householdId: string; day: string; slot: Slot; dishes: Dish[]; onEdit: (e: Editing) => void }

function SlotCell({ householdId, day, slot, dishes, onEdit }: SlotProps) {
  const where = `${slotName(slot).toLowerCase()} del ${weekdayName(day)}`
  return (
    <div className="flex min-w-0 flex-col gap-1">
      <h3 className="text-sm font-semibold uppercase tracking-wide text-slate-600">{slotName(slot)}</h3>
      {dishes.length ? (
        <ul aria-label={`${slotName(slot)} del ${weekdayName(day)}`} className="flex flex-col gap-1">
          {dishes.map((d) => (
            <li key={d.id} className="flex min-w-0 items-center gap-1">
              {d.recipe ? (
                <>
                  <span className="flex min-w-0 flex-1 flex-col">
                    <MealsLink href={recipePath(householdId, d.recipe)} className="flex min-h-11 items-center break-words font-semibold text-brand-700 underline-offset-2 outline-none hover:underline focus-visible:ring-2 focus-visible:ring-brand-600">
                      {dishTitle(d)}
                    </MealsLink>
                    {d.servings > 0 && <span className="text-xs text-slate-600">{servingsLabel(d.servings)}</span>}
                  </span>
                  <button
                    type="button"
                    aria-label={`Editar ${dishTitle(d)}`}
                    onClick={() => onEdit({ day, slot, dish: d })}
                    className="flex size-11 shrink-0 items-center justify-center rounded-full text-slate-600 outline-none focus-visible:ring-2 focus-visible:ring-brand-600 active:bg-slate-100"
                  >
                    <span aria-hidden="true">✏️</span>
                  </button>
                </>
              ) : (
                <button
                  type="button"
                  aria-label={`Editar ${dishTitle(d)}`}
                  onClick={() => onEdit({ day, slot, dish: d })}
                  className="flex min-h-11 min-w-0 flex-1 flex-col justify-center rounded-xl px-1 text-left outline-none focus-visible:ring-2 focus-visible:ring-brand-600 active:bg-slate-50"
                >
                  <span className="break-words text-slate-900">{dishTitle(d)}</span>
                  {d.servings > 0 && <span className="text-xs text-slate-600">{servingsLabel(d.servings)}</span>}
                </button>
              )}
            </li>
          ))}
        </ul>
      ) : (
        <p className="text-sm text-slate-500">Sin planificar</p>
      )}
      {dishes.length < MAX_DISHES && (
        <button
          type="button"
          aria-label={`Añadir plato a la ${where}`}
          onClick={() => onEdit({ day, slot, dish: null })}
          className="flex min-h-11 items-center gap-1 self-start rounded-xl px-2 font-semibold text-brand-700 outline-none focus-visible:ring-2 focus-visible:ring-brand-600 active:bg-slate-100"
        >
          <span aria-hidden="true">＋</span> Añadir
        </button>
      )}
    </div>
  )
}
