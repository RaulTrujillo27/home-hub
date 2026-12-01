import { useId, useState, type FormEvent } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Avatar } from '../../ui/Avatar'
import { Button } from '../../ui/Button'
import { Field, Select } from '../../ui/form'
import { useMembership } from '../contract'
import { calendarErrorMessage, exceptionsQuery, MAX_LOCATION, MAX_NOTES, MAX_TITLE } from './api'
import {
  COLORS, formDraft, formLength, formProblems, moveStart, reminderOptions, setAllDay, timeChanged,
  type EventForm, type FormProblems,
} from './editor'
import { usePeople, useSaveEvent, useHouseholdZone, type SaveTarget } from './hooks'
import { useReadOnly } from './offline'
import { REPEAT_OPTIONS, repeatSummary, repeatWarning, type RepeatKind } from './repeat'

type Props = {
  householdId: string
  target: SaveTarget
  initial: EventForm
  /** The series repeats ("todos" may drop the days changed one by one). */
  recurring?: boolean
  onDone: (said: string) => void
  onCancel: () => void
}

const swatch =
  'flex size-11 cursor-pointer items-center justify-center rounded-full has-[:checked]:ring-2 has-[:checked]:ring-slate-900 has-[:checked]:ring-offset-2 has-[:focus-visible]:outline has-[:focus-visible]:outline-2 has-[:focus-visible]:outline-brand-600'

/** Create an event, edit it ("todos" for a series) or edit one day ("solo este"). Errors inline. */
export function EventEditor({ householdId, target, initial, recurring = false, onDone, onCancel }: Props) {
  const timeZone = useHouseholdZone(householdId)
  const { members } = useMembership(householdId)
  const people = usePeople(householdId)
  const save = useSaveEvent(householdId, target)
  const readOnly = useReadOnly(householdId)
  const [f, setF] = useState<EventForm>(initial)
  const [endTouched, setEndTouched] = useState(false)
  const [problems, setProblems] = useState<FormProblems>({})
  const notesId = useId()

  const one = target.kind === 'one'
  // "Todos" on a series: changing the time drops every day changed or deleted one by one.
  const watchExceptions = target.kind === 'all' && recurring
  const exceptions = useQuery({ ...exceptionsQuery(householdId, target.kind === 'all' ? target.eventId : ''), enabled: watchExceptions })
  const losesDays = watchExceptions && timeChanged(initial, f, timeZone)
  const lost = losesDays ? (exceptions.data ?? []) : []
  const cancelled = lost.filter((x) => x.kind === 'cancelled').length

  // Current members, plus whoever left but is still on the event (D6).
  const memberIds = (members.data ?? []).map((m) => m.user)
  const choices = people([...memberIds, ...initial.members.filter((id) => !memberIds.includes(id))])
  const error = save.error ? calendarErrorMessage(save.error, { hub: one }) : null

  const set = (patch: Partial<EventForm>) => setF((prev) => ({ ...prev, ...patch }))
  function changeStart(startDay: string, startTime: string) {
    setF((prev) => (endTouched ? { ...prev, startDay, startTime } : moveStart(prev, startDay, startTime, formLength(prev, timeZone), timeZone)))
  }
  function changeEnd(patch: Partial<EventForm>) {
    setEndTouched(true)
    set(patch)
  }
  function toggleMember(id: string) {
    set({ members: f.members.includes(id) ? f.members.filter((x) => x !== id) : [...f.members, id] })
  }

  function submit(e: FormEvent) {
    e.preventDefault()
    const found = formProblems(f, timeZone)
    setProblems(found)
    if (Object.keys(found).length) return
    save.mutate(formDraft(f, timeZone), {
      onSuccess: () => onDone(target.kind === 'create' ? 'Evento creado.' : 'Cambios guardados.'),
    })
  }

  const saveLabel = save.isPending ? 'Guardando…' : lost.length ? 'Guardar y perder esos cambios' : target.kind === 'create' ? 'Guardar' : 'Guardar cambios'

  return (
    <form onSubmit={submit} noValidate className="flex flex-col gap-4">
      <Field label="Título" value={f.title} onChange={(e) => set({ title: e.target.value })} maxLength={MAX_TITLE} placeholder="Cita con el médico" autoFocus error={problems.title} />

      <label className="flex min-h-11 cursor-pointer items-center gap-3 font-medium text-slate-800">
        <input type="checkbox" className="size-5 accent-brand-600" checked={f.allDay} onChange={(e) => setF((prev) => setAllDay(prev, e.target.checked))} />
        Todo el día
      </label>
      {f.allDay ? (
        <div className="grid grid-cols-2 gap-2">
          <Field label="Primer día" type="date" value={f.startDay} onChange={(e) => changeStart(e.target.value, f.startTime)} />
          <Field label="Último día" type="date" value={f.endDay} min={f.startDay} onChange={(e) => changeEnd({ endDay: e.target.value })} />
        </div>
      ) : (
        <div className="grid grid-cols-2 gap-2">
          <Field label="Día de inicio" type="date" value={f.startDay} onChange={(e) => changeStart(e.target.value, f.startTime)} />
          <Field label="Hora de inicio" type="time" value={f.startTime} onChange={(e) => changeStart(f.startDay, e.target.value)} />
          <Field label="Día de fin" type="date" value={f.endDay} min={f.startDay} onChange={(e) => changeEnd({ endDay: e.target.value })} />
          <Field label="Hora de fin" type="time" value={f.endTime} onChange={(e) => changeEnd({ endTime: e.target.value })} />
        </div>
      )}
      {problems.end && <p role="alert" className="text-sm font-medium text-red-700">{problems.end}</p>}

      {!one && (
        <>
          <Select label="Se repite" value={f.repeat} onChange={(e) => set({ repeat: e.target.value as RepeatKind })}>
            {REPEAT_OPTIONS.map(([id, label]) => <option key={id} value={id}>{label}</option>)}
          </Select>
          <p aria-live="polite" className="font-semibold text-brand-700">{repeatSummary(f.repeat, f.startDay, f.until)}</p>
          {f.repeat !== 'none' && repeatWarning(f.repeat, f.startDay) && (
            <p className="rounded-xl bg-amber-50 p-3 text-sm text-amber-900">{repeatWarning(f.repeat, f.startDay)}</p>
          )}
          {f.repeat !== 'none' && (
            <Field label="Repetir hasta (opcional)" type="date" value={f.until} min={f.startDay} onChange={(e) => set({ until: e.target.value })} error={problems.until} />
          )}
        </>
      )}
      {one && <p className="text-sm text-slate-600">Solo cambia este día; el resto de la serie queda igual.</p>}

      <fieldset className="flex flex-col gap-1.5">
        <legend className="mb-1.5 font-medium text-slate-800">Quién</legend>
        <ul className="flex flex-col gap-1">
          {choices.map((p) => (
            <li key={p.id}>
              <label className="flex min-h-11 cursor-pointer items-center gap-2 rounded-xl border border-slate-200 bg-white px-2">
                <input type="checkbox" className="size-5 accent-brand-600" checked={f.members.includes(p.id)} onChange={() => toggleMember(p.id)} />
                <Avatar name={p.avatarName} color={p.color} size="sm" />
                <span className="truncate">{p.name}</span>
              </label>
            </li>
          ))}
        </ul>
        <p className="text-sm text-slate-600">Si no marcas a nadie, es de toda la casa.</p>
      </fieldset>

      <Field label="Lugar (opcional)" value={f.location} onChange={(e) => set({ location: e.target.value })} maxLength={MAX_LOCATION} autoComplete="off" />
      <div className="flex flex-col gap-1.5">
        <label htmlFor={notesId} className="font-medium text-slate-800">Notas (opcional)</label>
        <textarea
          id={notesId}
          value={f.notes}
          onChange={(e) => set({ notes: e.target.value })}
          maxLength={MAX_NOTES}
          rows={3}
          className="rounded-xl border border-slate-300 bg-white p-3 text-base outline-none focus-visible:ring-2 focus-visible:ring-brand-600"
        />
      </div>

      <fieldset className="flex flex-col gap-1.5">
        <legend className="mb-1.5 font-medium text-slate-800">Color</legend>
        <div className="flex flex-wrap gap-1.5">
          {COLORS.map(([id, name, hex]) => (
            <label key={id} className={swatch}>
              <input type="radio" name="color" className="sr-only" checked={f.color === id} onChange={() => set({ color: id })} />
              <span aria-hidden="true" className="size-8 rounded-full" style={{ backgroundColor: hex }} />
              <span className="sr-only">{name}</span>
            </label>
          ))}
        </div>
      </fieldset>

      <Select label="Recordatorio" value={f.reminder} onChange={(e) => set({ reminder: e.target.value as EventForm['reminder'] })}>
        {reminderOptions(f.allDay).map(([id, label]) => <option key={id} value={id}>{label}</option>)}
      </Select>
      <p className="-mt-2 text-sm text-slate-600">Los avisos llegarán cuando la app tenga notificaciones.</p>

      <div aria-live="polite">
        {lost.length > 0 && (
          <p className="rounded-xl bg-amber-50 p-3 text-sm text-amber-900">
            {`Se perderán los cambios hechos a ${lost.length === 1 ? '1 día suelto' : `${lost.length} días sueltos`}.`}
            {cancelled > 0 && ' Los días borrados volverán a aparecer.'}
          </p>
        )}
      </div>
      {losesDays && exceptions.isError && <p role="alert" className="text-sm font-medium text-red-700">{calendarErrorMessage(exceptions.error)}</p>}

      {error && <p role="alert" className="text-sm font-medium text-red-700">{error}</p>}
      {readOnly && <p role="status" className="text-sm text-slate-700">Sin conexión: para guardar necesitas conexión.</p>}
      <div className="flex gap-2">
        <Button type="submit" disabled={readOnly || save.isPending || (losesDays && exceptions.isPending)} className="flex-1">{saveLabel}</Button>
        <Button variant="secondary" onClick={onCancel} disabled={save.isPending}>Cancelar</Button>
      </div>
    </form>
  )
}
