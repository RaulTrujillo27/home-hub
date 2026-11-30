import { useState, type FormEvent, type ReactNode } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Avatar } from '../../ui/Avatar'
import { Button } from '../../ui/Button'
import { Field, Select } from '../../ui/form'
import { useMembership, usePerson } from '../contract'
import { choresErrorMessage, marksCountQuery, MAX_ICON, MAX_TITLE, type AssignMode, type Task } from './api'
import { localDay, relativeDay, todayIn } from './days'
import { moveItem, TASK_GONE, useDeleteTask, useHouseholdZone, useSaveTask } from './hooks'
import { repeatProblem, repeatSummary, sortWeekdays, WEEKDAYS, type Repeat, type RepeatKind, type Weekday } from './repeat'

type Props = { householdId: string; task: Task | null; onDone: (said: string) => void; onCancel: () => void }

type Problems = Partial<Record<'title' | 'repeat' | 'first' | 'assign', string>>

const REPEAT_OPTIONS: [RepeatKind, string][] = [
  ['every_days', 'Cada cierto número de días'],
  ['weekdays', 'Ciertos días de la semana'],
  ['monthly', 'Un día al mes'],
]
const MODES: [AssignMode, string][] = [['fixed', 'Una persona'], ['rotation', 'Por turnos'], ['anyone', 'Cualquiera']]

const chip =
  'flex min-h-11 cursor-pointer items-center justify-center gap-2 rounded-xl text-center border border-slate-300 bg-white px-3 font-medium text-slate-800 has-[:checked]:border-brand-600 has-[:checked]:bg-teal-50 has-[:checked]:text-brand-700 has-[:focus-visible]:ring-2 has-[:focus-visible]:ring-brand-600'

/** Add (task = null) or edit a task: title, icon, repetition (D1), first day and who (D7). Errors inline. */
export function TaskForm({ householdId, task, onDone, onCancel }: Props) {
  const timeZone = useHouseholdZone(householdId)
  const today = todayIn(timeZone)
  const { userId, members } = useMembership(householdId)
  const person = usePerson(householdId)
  const save = useSaveTask(householdId, task)

  const [title, setTitle] = useState(task?.title ?? '')
  const [icon, setIcon] = useState(task?.icon ?? '')
  const [kind, setKind] = useState<RepeatKind>(task?.repeat ?? 'every_days')
  const [interval, setIntervalDays] = useState(String(task?.interval_days || 1))
  const [weekdays, setWeekdays] = useState<Weekday[]>(sortWeekdays(task?.weekdays ?? []))
  const [monthDay, setMonthDay] = useState(task?.month_day ? String(task.month_day) : String(Number(today.slice(8))))
  const [firstDay, setFirstDay] = useState(today)
  const [mode, setMode] = useState<AssignMode>(task?.assign_mode ?? 'anyone')
  const [assignee, setAssignee] = useState(task?.assignee ?? '')
  // Turn order and who takes part (D7): null until the user changes it.
  const [order, setOrder] = useState<string[] | null>(null)
  const [included, setIncluded] = useState<string[] | null>(null)
  const [moved, setMoved] = useState('')
  const [problems, setProblems] = useState<Problems>({})
  const [confirming, setConfirming] = useState(false)

  const memberIds = (members.data ?? []).map((m) => m.user)
  const isMember = (id: string) => memberIds.includes(id)
  const taskRotation = task?.assign_mode === 'rotation' ? task.rotation : []
  const turnOrder = order ?? [...taskRotation.filter(isMember), ...memberIds.filter((id) => !taskRotation.includes(id))]
  const inTurns = included ?? (taskRotation.length ? taskRotation.filter(isMember) : memberIds)
  const fixedPerson = isMember(assignee) ? assignee : userId

  const repeat: Repeat = {
    repeat: kind,
    interval_days: kind === 'every_days' ? Number(interval) : 0,
    weekdays: kind === 'weekdays' ? weekdays : [],
    month_day: kind === 'monthly' ? Number(monthDay) : 0,
  }
  const summary = repeatSummary(repeat)
  // D7: whoever left is skipped; the warning tells before saving.
  const gone = members.data
    ? [...new Set([...(task?.assign_mode === 'fixed' && task.assignee ? [task.assignee] : []), ...taskRotation])].filter((id) => !isMember(id))
    : []
  const error = save.error ? choresErrorMessage(save.error, { notFound: TASK_GONE }) : null

  function toggleDay(day: Weekday) {
    setWeekdays(sortWeekdays(weekdays.includes(day) ? weekdays.filter((d) => d !== day) : [...weekdays, day]))
  }

  function move(i: number, delta: -1 | 1) {
    const next = moveItem(turnOrder, i, delta)
    setOrder(next)
    setMoved(`${person(turnOrder[i]!).name} pasa al puesto ${i + delta + 1}.`)
  }

  function toggleTurn(id: string) {
    setIncluded(inTurns.includes(id) ? inTurns.filter((x) => x !== id) : [...inTurns, id])
  }

  function submit(e: FormEvent) {
    e.preventDefault()
    const text = title.trim()
    const rotation = turnOrder.filter((id) => inTurns.includes(id))
    const found: Problems = {}
    if (!text) found.title = 'Escribe el título.'
    const bad = repeatProblem(repeat)
    if (bad) found.repeat = bad
    if (!task && (!firstDay || firstDay < today)) found.first = firstDay ? 'La primera vez no puede ser anterior a hoy.' : 'Elige la primera vez.'
    if (mode === 'fixed' && !fixedPerson) found.assign = 'Elige a la persona a la que le toca.'
    if (mode === 'rotation' && !rotation.length) found.assign = 'Elige al menos una persona para los turnos.'
    setProblems(found)
    if (Object.keys(found).length) return
    const draft = {
      title: text, icon: icon.trim(), ...repeat,
      assign_mode: mode, assignee: mode === 'fixed' ? fixedPerson : '', rotation: mode === 'rotation' ? rotation : [],
    }
    save.mutate({ draft, firstDay }, { onSuccess: () => onDone(task ? 'Cambios guardados.' : 'Tarea creada.') })
  }

  if (task && confirming) return <ConfirmDelete householdId={householdId} task={task} onBack={() => setConfirming(false)} onDone={onDone} />

  return (
    <form onSubmit={submit} noValidate className="flex flex-col gap-4">
      <Field label="Título" value={title} onChange={(e) => setTitle(e.target.value)} maxLength={MAX_TITLE} placeholder="Sacar la basura" autoFocus error={problems.title} />
      <Field label="Icono (opcional)" value={icon} onChange={(e) => setIcon(e.target.value)} maxLength={MAX_ICON} placeholder="🗑️" autoComplete="off" hint="Un emoji para reconocerla de un vistazo." />

      <Select label="Se repite" value={kind} onChange={(e) => setKind(e.target.value as RepeatKind)}>
        {REPEAT_OPTIONS.map(([id, label]) => <option key={id} value={id}>{label}</option>)}
      </Select>
      {kind === 'every_days' && (
        <Field label="Cada cuántos días" type="number" inputMode="numeric" min={1} max={365} value={interval} onChange={(e) => setIntervalDays(e.target.value)} />
      )}
      {kind === 'weekdays' && (
        <fieldset className="flex flex-col gap-1.5">
          <legend className="mb-1.5 font-medium text-slate-800">Días de la semana</legend>
          <div className="grid grid-cols-4 gap-1.5">
            {WEEKDAYS.map(([id, name]) => (
              <label key={id} className={chip}>
                <input type="checkbox" className="sr-only" checked={weekdays.includes(id)} onChange={() => toggleDay(id)} aria-label={name} />
                <span aria-hidden="true">{name.slice(0, 3)}</span>
              </label>
            ))}
          </div>
        </fieldset>
      )}
      {kind === 'monthly' && (
        <Field label="Día del mes" type="number" inputMode="numeric" min={1} max={31} value={monthDay} onChange={(e) => setMonthDay(e.target.value)} />
      )}
      <p aria-live="polite" className="font-semibold text-brand-700">{summary}</p>
      {problems.repeat && <p role="alert" className="text-sm font-medium text-red-700">{problems.repeat}</p>}

      {task ? (
        <p className="text-sm text-slate-600">{`Próxima vez: ${relativeDay(localDay(task.due_on, timeZone), today)}. Si cambias la repetición, se recalcula desde hoy.`}</p>
      ) : (
        <Field label="Primera vez" type="date" min={today} value={firstDay} onChange={(e) => setFirstDay(e.target.value)} error={problems.first} />
      )}

      <fieldset className="flex flex-col gap-1.5">
        <legend className="mb-1.5 font-medium text-slate-800">¿A quién le toca?</legend>
        <div className="grid grid-cols-3 gap-1.5">
          {MODES.map(([id, label]) => (
            <label key={id} className={chip}>
              <input type="radio" name="assign_mode" className="sr-only" checked={mode === id} onChange={() => setMode(id)} />
              {label}
            </label>
          ))}
        </div>
      </fieldset>
      {gone.map((id) => (
        <p key={id} className="rounded-xl bg-amber-50 p-3 text-sm text-amber-900">
          {`${person(id, 'Antiguo miembro').name} ya no está en la casa: ${task?.assign_mode === 'fixed' ? 'elige a otra persona.' : 'se quitará de los turnos.'}`}
        </p>
      ))}
      {mode === 'fixed' && (
        <Select label="Persona" value={fixedPerson} onChange={(e) => setAssignee(e.target.value)}>
          {members.data?.map((m) => <option key={m.user} value={m.user}>{person(m.user).name}</option>)}
        </Select>
      )}
      {mode === 'rotation' && (
        <Turns
          order={turnOrder}
          included={inTurns}
          name={(id) => person(id)}
          onToggle={toggleTurn}
          onMove={move}
        />
      )}
      <p role="status" aria-live="polite" className="sr-only">{moved}</p>
      {mode === 'anyone' && <p className="text-sm text-slate-600">La hace quien pueda; el historial guarda quién fue.</p>}
      {problems.assign && <p role="alert" className="text-sm font-medium text-red-700">{problems.assign}</p>}

      {error && <p role="alert" className="text-sm font-medium text-red-700">{error}</p>}
      <div className="flex gap-2">
        <Button type="submit" disabled={save.isPending} className="flex-1">
          {save.isPending ? 'Guardando…' : task ? 'Guardar cambios' : 'Guardar'}
        </Button>
        <Button variant="secondary" onClick={onCancel} disabled={save.isPending}>Cancelar</Button>
      </div>
      {task && (
        <Button variant="ghost" className="self-start text-red-700" onClick={() => setConfirming(true)} disabled={save.isPending}>
          Borrar tarea
        </Button>
      )}
    </form>
  )
}

type TurnsProps = {
  order: string[]
  included: string[]
  name: (id: string) => { name: string; color: string }
  onToggle: (id: string) => void
  onMove: (i: number, delta: -1 | 1) => void
}

/** Who takes part and in which order, with accessible up/down buttons (D7). */
function Turns({ order, included, name, onToggle, onMove }: TurnsProps): ReactNode {
  return (
    <div className="flex flex-col gap-1.5">
      <p className="font-medium text-slate-800">Orden de los turnos</p>
      <ol aria-label="Orden de los turnos" className="flex flex-col gap-1">
        {order.map((id, i) => {
          const p = name(id)
          return (
            <li key={id} className="flex min-h-12 items-center gap-1 rounded-xl border border-slate-200 bg-white pl-2">
              <label className="flex min-h-11 min-w-0 flex-1 cursor-pointer items-center gap-2">
                <input type="checkbox" className="size-5 accent-brand-600" checked={included.includes(id)} onChange={() => onToggle(id)} />
                <Avatar name={p.name} color={p.color} size="sm" />
                <span className="truncate">{p.name}</span>
              </label>
              <Button variant="ghost" className="min-w-11 px-3" disabled={i === 0} onClick={() => onMove(i, -1)} aria-label={`Subir a ${p.name}`}>
                <span aria-hidden="true">↑</span>
              </Button>
              <Button variant="ghost" className="min-w-11 px-3" disabled={i === order.length - 1} onClick={() => onMove(i, 1)} aria-label={`Bajar a ${p.name}`}>
                <span aria-hidden="true">↓</span>
              </Button>
            </li>
          )
        })}
      </ol>
      <p className="text-sm text-slate-600">Marca quién participa. Quien entre nuevo en la casa no se añade solo.</p>
    </div>
  )
}

type ConfirmProps = { householdId: string; task: Task; onBack: () => void; onDone: (said: string) => void }

/** D12: deleting a task deletes its history too, and says how much. */
function ConfirmDelete({ householdId, task, onBack, onDone }: ConfirmProps) {
  const count = useQuery(marksCountQuery(householdId, task.id))
  const remove = useDeleteTask(householdId, task)
  const error = remove.error ? choresErrorMessage(remove.error, { notFound: TASK_GONE }) : null
  const n = count.data
  const marks = count.isPending
    ? 'Contando las veces anotadas…'
    : count.isError
      ? choresErrorMessage(count.error, { hub: true })
      : n === 0
        ? 'No tiene veces anotadas.'
        : n === 1
          ? 'Se borrará también la vez anotada.'
          : `Se borrarán también las ${n} veces anotadas.`
  return (
    <div className="flex flex-col gap-4">
      <p className="text-slate-800">{`¿Borrar «${task.title}»?`}</p>
      <p className="font-medium text-slate-800">{marks}</p>
      <p className="text-sm text-slate-600">Para dejar de hacerla sin perder lo anotado, mejor ponla en pausa.</p>
      {error && <p role="alert" className="text-sm font-medium text-red-700">{error}</p>}
      <div className="flex gap-2">
        <Button variant="danger" className="flex-1" disabled={remove.isPending} onClick={() => remove.mutate(undefined, { onSuccess: () => onDone('Tarea borrada.') })}>
          {remove.isPending ? 'Borrando…' : 'Sí, borrar'}
        </Button>
        <Button variant="secondary" onClick={onBack} disabled={remove.isPending} autoFocus>No, volver</Button>
      </div>
    </div>
  )
}
