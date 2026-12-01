import { useState, type ReactNode } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Button } from '../../ui/Button'
import { ErrorState } from '../../ui/ErrorState'
import { Sheet } from '../../ui/Sheet'
import { Skeleton } from '../../ui/Skeleton'
import { calendarErrorMessage, EVENT_GONE, eventQuery, exceptionQuery, isStatus, type CalendarEvent, type Occurrence } from './api'
import { dayLabel, localDay } from './days'
import { colorName, formFrom, reminderLabel } from './editor'
import { EventEditor } from './EventEditor'
import { useDeleteEvent, useHouseholdZone, usePeople } from './hooks'
import { timeRange } from './labels'
import { useReadOnly } from './offline'
import { ColorDot, PeopleList, ReadOnlyNotice } from './parts'
import { repeatSummary } from './repeat'

type Step = 'view' | 'edit-choice' | 'delete-choice' | 'edit-one' | 'edit-all'

type Props = { householdId: string; occurrence: Occurrence; onClose: () => void; onDone: (said: string) => void }

/**
 * Sheet of an occurrence: all its data, "Editar" and "Borrar"; on a series,
 * "Solo este día" / "Todos los días" (D5: "todos" also changes the past).
 * Deleting asks first (D7: no undo).
 */
export function EventDetail({ householdId, occurrence: o, onClose, onDone }: Props) {
  const timeZone = useHouseholdZone(householdId)
  const [step, setStep] = useState<Step>('view')
  const event = useQuery(eventQuery(householdId, o.event))
  // A day changed on its own keeps its own notes.
  const exception = useQuery({ ...exceptionQuery(householdId, o.exception), enabled: !!o.exception && o.has_notes })

  const title = step === 'edit-one' ? 'Editar este día' : step === 'edit-all' ? (o.recurring ? 'Editar todos los días' : 'Editar evento') : o.title

  let body: ReactNode
  if (event.isPending || (exception.isPending && exception.fetchStatus !== 'idle')) body = <Skeleton label="Cargando evento…" lines={3} />
  else if (event.isError) {
    body = isStatus(event.error, 404)
      ? <ErrorState message={EVENT_GONE} />
      : <ErrorState message={calendarErrorMessage(event.error)} onRetry={() => void event.refetch()} />
  } else {
    const notes = o.exception ? (exception.data?.notes ?? '') : event.data.notes
    const fields = { ...o, notes }
    if (step === 'edit-one') {
      body = (
        <EventEditor householdId={householdId} target={{ kind: 'one', eventId: o.event, day: o.day }} initial={formFrom(fields, timeZone, notes)}
          onCancel={() => setStep('view')} onDone={onDone} />
      )
    } else if (step === 'edit-all') {
      body = (
        <EventEditor householdId={householdId} target={{ kind: 'all', eventId: o.event }} initial={formFrom(event.data, timeZone)}
          recurring={event.data.repeat !== 'none'} onCancel={() => setStep('view')} onDone={onDone} />
      )
    } else if (step === 'delete-choice') {
      body = <DeleteChoice householdId={householdId} occurrence={o} onBack={() => setStep('view')} onDone={onDone} />
    } else if (step === 'edit-choice') {
      body = (
        <div className="flex flex-col gap-3">
          <p className="text-slate-800">¿Qué quieres cambiar?</p>
          <Button variant="secondary" onClick={() => setStep('edit-one')}>Solo este día</Button>
          <Button variant="secondary" onClick={() => setStep('edit-all')}>Todos los días</Button>
          <p className="text-sm text-slate-600">«Todos los días» cambia también los días pasados.</p>
          <Button variant="ghost" className="self-start" onClick={() => setStep('view')}>Volver</Button>
        </div>
      )
    } else {
      body = <Details occurrence={o} event={event.data} notes={notes} householdId={householdId} savedAt={event.data.fromDevice ?? event.dataUpdatedAt}
        onEdit={() => setStep(o.recurring ? 'edit-choice' : 'edit-all')} onDelete={() => setStep('delete-choice')} />
    }
  }

  return (
    <Sheet open onClose={onClose} title={title}>
      {body}
    </Sheet>
  )
}

type DetailsProps = {
  householdId: string; occurrence: Occurrence; event: CalendarEvent; notes: string; savedAt: number; onEdit: () => void; onDelete: () => void
}

function Details({ householdId, occurrence: o, event, notes, savedAt, onEdit, onDelete }: DetailsProps) {
  const readOnly = useReadOnly(householdId)
  const timeZone = useHouseholdZone(householdId)
  const people = usePeople(householdId)
  const first = o.days[0] ?? o.day
  const last = o.days[o.days.length - 1] ?? first
  const seriesStart = localDay(event.start, timeZone)
  const seriesUntil = event.repeat_until ? localDay(event.repeat_until, timeZone) : ''
  return (
    <div className="flex flex-col gap-4">
      {readOnly && <ReadOnlyNotice savedAt={savedAt} />}
      <dl className="flex flex-col gap-3">
        <Item label="Cuándo">
          <p className="first-letter:uppercase">{last !== first ? `Del ${dayLabel(first)} al ${dayLabel(last)}` : dayLabel(first)}</p>
          <p>{timeRange(o, timeZone)}</p>
        </Item>
        {o.recurring && (
          <Item label="Se repite">
            <p>{repeatSummary(event.repeat, seriesStart, seriesUntil)}</p>
            {o.exception && <p className="text-sm text-slate-600">Este día se ha cambiado aparte del resto.</p>}
          </Item>
        )}
        <Item label="Quién"><PeopleList people={people(o.members)} /></Item>
        {o.location && <Item label="Lugar"><p className="break-words">{o.location}</p></Item>}
        {notes && <Item label="Notas"><p className="whitespace-pre-wrap break-words">{notes}</p></Item>}
        <Item label="Recordatorio"><p>{reminderLabel(o.reminder)}</p></Item>
        <Item label="Color">
          <p className="flex items-center gap-2"><ColorDot color={o.color} /><span>{colorName(o.color)}</span></p>
        </Item>
      </dl>
      <div className="flex gap-2">
        <Button className="flex-1" disabled={readOnly} onClick={onEdit}>Editar</Button>
        <Button variant="secondary" className="text-red-700" disabled={readOnly} onClick={onDelete}>Borrar</Button>
      </div>
    </div>
  )
}

function Item({ label, children }: { label: string; children: ReactNode }) {
  return (
    <div className="flex flex-col gap-0.5">
      <dt className="text-sm font-semibold uppercase tracking-wide text-slate-600">{label}</dt>
      <dd className="text-slate-900">{children}</dd>
    </div>
  )
}

type DeleteProps = { householdId: string; occurrence: Occurrence; onBack: () => void; onDone: (said: string) => void }

/** Confirmation (D7: no undo); on a series, only this day or all of them. */
function DeleteChoice({ householdId, occurrence: o, onBack, onDone }: DeleteProps) {
  const remove = useDeleteEvent(householdId)
  const readOnly = useReadOnly(householdId)
  const one = remove.variables?.kind === 'one'
  const error = remove.error ? calendarErrorMessage(remove.error, { hub: one }) : null
  const run = (kind: 'one' | 'all') =>
    remove.mutate(kind === 'one' ? { kind, eventId: o.event, day: o.day } : { kind, eventId: o.event }, {
      onSuccess: () => onDone(kind === 'one' ? 'Día borrado.' : 'Evento borrado.'),
    })
  return (
    <div className="flex flex-col gap-3">
      {o.recurring ? (
        <>
          <p className="text-slate-800">¿Qué quieres borrar?</p>
          <Button variant="danger" disabled={remove.isPending || readOnly} onClick={() => run('one')}>Solo este día</Button>
          <Button variant="danger" disabled={remove.isPending || readOnly} onClick={() => run('all')}>Todos los días</Button>
          <p className="text-sm text-slate-600">«Todos los días» borra el evento entero, también los días pasados. No se puede deshacer.</p>
        </>
      ) : (
        <>
          <p className="text-slate-800">{`¿Borrar «${o.title}»?`}</p>
          <p className="text-sm text-slate-600">No se puede deshacer.</p>
          <Button variant="danger" disabled={remove.isPending || readOnly} onClick={() => run('all')}>{remove.isPending ? 'Borrando…' : 'Sí, borrar'}</Button>
        </>
      )}
      {error && <p role="alert" className="text-sm font-medium text-red-700">{error}</p>}
      <Button variant="secondary" onClick={onBack} disabled={remove.isPending} autoFocus>No, volver</Button>
    </div>
  )
}
