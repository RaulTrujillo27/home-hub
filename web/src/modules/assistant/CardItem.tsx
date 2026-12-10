import { useId, useState, type ReactNode } from 'react'
import { Button } from '../../ui/Button'
import { Field, Select } from '../../ui/form'
import {
  MAX_CHORE_TITLE, MAX_EVENT_TITLE, MAX_NAME, MAX_QUANTITY, MAX_UNIT,
  type Card, type ChoreRepeat, type EventRepeat, type Weekday,
} from './api'
import { CHORE_REPEATS, details, EVENT_REPEATS, KIND_INFO, problem, titleOf, WEEKDAYS, type Draft } from './cards'

export type Person = { id: string; name: string }

type Props = {
  card: Draft
  index: number
  people: Person[]
  /** Error of the last save attempt on this card. */
  error?: string
  disabled: boolean
  onChange: (patch: Partial<Card>) => void
  onRemove: () => void
}

const chipCls =
  'flex min-h-11 min-w-11 cursor-pointer items-center justify-center gap-2 rounded-xl border border-slate-300 bg-white px-3 has-[:checked]:border-brand-600 has-[:checked]:bg-slate-100 has-[:focus-visible]:ring-2 has-[:focus-visible]:ring-brand-600'

const intOrUndefined = (v: string) => (v === '' ? undefined : Math.trunc(Number(v)))

/** One proposal: what it says, "Corregir" to edit it inline and "Quitar". */
export function CardItem({ card, index, people, error, disabled, onChange, onRemove }: Props) {
  // Open from the start when the card needs something (a day, who) or failed.
  const [editing, setEditing] = useState(() => problem(card) !== null || !!card.ask_who)
  const info = KIND_INFO[card.kind]
  const title = titleOf(card) || 'Sin nombre'
  const nameOf = (id: string) => people.find((p) => p.id === id)?.name ?? 'Alguien que ya no está'
  const open = editing || !!error

  return (
    <li className={`flex flex-col gap-3 rounded-2xl border bg-white p-4 ${error ? 'border-red-600' : 'border-slate-200'}`}>
      <div className="flex items-start gap-3">
        <span aria-hidden="true" className="text-2xl">{info.icon}</span>
        <div className="min-w-0 flex-1">
          <p className="text-sm font-semibold uppercase tracking-wide text-slate-600">
            <span className="sr-only">{`Tarjeta ${index + 1}: `}</span>
            {info.label}
          </p>
          <p className="break-words text-lg font-semibold">{title}</p>
          <p className="break-words text-slate-700">{details(card, nameOf).join(' · ')}</p>
        </div>
      </div>
      {card.ask_who && !card.people?.length && (
        <p className="rounded-xl bg-amber-50 p-2 text-amber-900">¿Quién? No sé a quién te refieres: elige en «Corregir» o déjalo así.</p>
      )}
      {error && <p role="alert" className="font-medium text-red-700">{error}</p>}
      {open && <CardEditor card={card} people={people} onChange={onChange} />}
      <div className="flex gap-2">
        {!error && (
          <Button variant="secondary" className="flex-1" aria-expanded={open} disabled={disabled} onClick={() => setEditing(!open)}
            aria-label={open ? `Listo: ${title}` : `Corregir: ${title}`}>
            {open ? 'Listo' : 'Corregir'}
          </Button>
        )}
        <Button variant="ghost" className="flex-1" disabled={disabled} onClick={onRemove} aria-label={`Quitar: ${title}`}>Quitar</Button>
      </div>
    </li>
  )
}

function CardEditor({ card, people, onChange }: { card: Card; people: Person[]; onChange: (patch: Partial<Card>) => void }) {
  switch (card.kind) {
    case 'shopping':
      return (
        <div className="flex flex-col gap-3">
          <Field label="Producto" value={card.name ?? ''} maxLength={MAX_NAME} onChange={(e) => onChange({ name: e.target.value })} />
          <div className="grid grid-cols-2 gap-2">
            <Field label="Cantidad" type="number" inputMode="decimal" min={0} max={MAX_QUANTITY} step="any" value={card.quantity ?? ''}
              onChange={(e) => onChange({ quantity: e.target.value === '' ? undefined : Number(e.target.value) })} />
            <Field label="Unidad" value={card.unit ?? ''} maxLength={MAX_UNIT} onChange={(e) => onChange({ unit: e.target.value })} />
          </div>
          {card.list && (
            <div className="flex flex-col gap-1">
              <p className="text-slate-700">Va a la lista que has dicho.</p>
              <Button variant="secondary" onClick={() => onChange({ list: undefined })}>Usar la lista principal</Button>
            </div>
          )}
        </div>
      )
    case 'event':
      return (
        <div className="flex flex-col gap-3">
          <Field label="Título" value={card.title ?? ''} maxLength={MAX_EVENT_TITLE} onChange={(e) => onChange({ title: e.target.value })} />
          <div className="grid grid-cols-2 gap-2">
            <Field label="Día" type="date" value={card.day ?? ''} onChange={(e) => onChange({ day: e.target.value || undefined })} />
            <Field label="Hora (vacía = todo el día)" type="time" value={card.time ?? ''} onChange={(e) => onChange({ time: e.target.value || undefined })} />
          </div>
          <Select label="Se repite" value={card.repeat ?? 'none'} onChange={(e) => onChange({ repeat: e.target.value as EventRepeat })}>
            {EVENT_REPEATS.map(([id, label]) => <option key={id} value={id}>{label}</option>)}
          </Select>
          <PeoplePicker legend="Quién va" empty="Sin nadie marcado: toda la casa." people={people} value={card.people ?? []}
            onChange={(ids) => onChange({ people: ids })} />
        </div>
      )
    case 'chore':
      return (
        <div className="flex flex-col gap-3">
          <Field label="Tarea" value={card.title ?? ''} maxLength={MAX_CHORE_TITLE} onChange={(e) => onChange({ title: e.target.value })} />
          <Select label="Se repite" value={card.repeat ?? 'once'} onChange={(e) => onChange({ repeat: e.target.value as ChoreRepeat })}>
            {CHORE_REPEATS.map(([id, label]) => <option key={id} value={id}>{label}</option>)}
          </Select>
          {card.repeat === 'every_days' && (
            <Field label="Cada cuántos días" type="number" inputMode="numeric" min={1} max={365} value={card.interval_days ?? ''}
              onChange={(e) => onChange({ interval_days: intOrUndefined(e.target.value) })} />
          )}
          {card.repeat === 'weekdays' && (
            <Fieldset legend="Qué días">
              <div className="grid grid-cols-7 gap-1">
                {WEEKDAYS.map(([id, short, name]) => (
                  <label key={id} className={chipCls}>
                    <input type="checkbox" className="sr-only" aria-label={name} checked={card.weekdays?.includes(id) ?? false}
                      onChange={(e) => onChange({ weekdays: toggle(card.weekdays ?? [], id, e.target.checked) as Weekday[] })} />
                    <span aria-hidden="true" className="font-semibold">{short}</span>
                  </label>
                ))}
              </div>
            </Fieldset>
          )}
          {card.repeat === 'monthly' && (
            <Field label="Día del mes" type="number" inputMode="numeric" min={1} max={31} value={card.month_day ?? ''}
              onChange={(e) => onChange({ month_day: intOrUndefined(e.target.value) })} />
          )}
          <Field label={card.repeat === 'once' || !card.repeat ? 'Día (vacío = sin fecha)' : 'Primera vez (vacía = hoy)'} type="date"
            value={card.first_day ?? ''} onChange={(e) => onChange({ first_day: e.target.value || undefined })} />
          <PeoplePicker legend="A quién le toca" empty="Sin nadie marcado: a cualquiera." people={people} value={card.people ?? []}
            onChange={(ids) => onChange({ people: ids })} />
        </div>
      )
  }
}

function toggle<T>(list: T[], value: T, on: boolean): T[] {
  return on ? (list.includes(value) ? list : [...list, value]) : list.filter((v) => v !== value)
}

function Fieldset({ legend, hint, children }: { legend: string; hint?: string; children: ReactNode }) {
  const id = useId()
  return (
    <fieldset className="flex flex-col gap-1.5" aria-describedby={hint ? id : undefined}>
      <legend className="mb-1.5 font-medium text-slate-800">{legend}</legend>
      {children}
      {hint && <p id={id} className="text-sm text-slate-600">{hint}</p>}
    </fieldset>
  )
}

function PeoplePicker({ legend, empty, people, value, onChange }: {
  legend: string; empty: string; people: Person[]; value: string[]; onChange: (ids: string[]) => void
}) {
  // Someone chosen who is no longer listed stays visible so it can be unticked.
  const gone = value.filter((id) => !people.some((p) => p.id === id)).map((id) => ({ id, name: 'Alguien que ya no está' }))
  return (
    <Fieldset legend={legend} hint={empty}>
      <div className="flex flex-wrap gap-2">
        {[...people, ...gone].map((p) => (
          <label key={p.id} className={chipCls}>
            <input type="checkbox" className="size-5 accent-brand-600" checked={value.includes(p.id)}
              onChange={(e) => onChange(toggle(value, p.id, e.target.checked))} />
            <span>{p.name}</span>
          </label>
        ))}
      </div>
    </Fieldset>
  )
}
