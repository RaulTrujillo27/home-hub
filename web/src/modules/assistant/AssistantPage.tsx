import { useEffect, useId, useRef, useState, type FormEvent, type RefObject } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { Button } from '../../ui/Button'
import { ErrorState } from '../../ui/ErrorState'
import { expectedMessage, useHouseholdId, useMembership, usePerson } from '../contract'
import { MAX_TEXT, statusQuery, type Created, type Unclear } from './api'
import { CardItem, type Person } from './CardItem'
import { clearHandOff, KIND_INFO, peekHandOff, titleOf } from './cards'
import { useAssistant, useElapsed } from './hooks'

const EXAMPLES: Record<string, string> = {
  shopping: 'compra leche y dos barras de pan',
  calendar: 'el martes dentista a las 17',
  chores: 'que alguien saque la basura los jueves',
}
const PAGES: Record<string, string> = { shopping: 'Ver la compra', calendar: 'Ver el calendario', chores: 'Ver las tareas' }
const WHERE: Record<string, string> = { shopping: 'en la compra', calendar: 'en el calendario', chores: 'en tareas' }
/** Expected engine time, for the progress bar (the server gives up at 60 s by default). */
const EXPECTED_SECONDS = 60

const linkCls =
  'flex min-h-11 items-center justify-center rounded-xl border border-slate-300 bg-white px-4 font-semibold text-brand-700 outline-none focus-visible:ring-2 focus-visible:ring-brand-600'

/** /h/$householdId/assistant: write one sentence, review the proposals, save them all (#157). */
export function AssistantPage() {
  const householdId = useHouseholdId()
  // Remount per household: a sentence or proposal never carries over to another one.
  return <AssistantHousehold key={householdId} householdId={householdId} />
}

function AssistantHousehold({ householdId }: { householdId: string }) {
  // The widget's sentence, handed off in memory; forgotten once read.
  const [text, setText] = useState(() => peekHandOff(householdId))
  useEffect(() => clearHandOff(), [])
  const status = useQuery(statusQuery(householdId))
  // Once saved, the sentence goes too (CA-13).
  const a = useAssistant(householdId, () => setText(''))
  const { members } = useMembership(householdId)
  const person = usePerson(householdId)
  const people: Person[] = (members.data ?? []).map((m) => ({ id: m.user, name: person(m.user).name }))
  const textId = useId()
  const resultRef = useRef<HTMLHeadingElement>(null)
  const { state } = a
  const thinking = state.phase === 'thinking'

  // Keyboard and screen reader users land on the result.
  useEffect(() => {
    if (state.phase === 'proposal' || state.phase === 'saved' || state.phase === 'nothing') resultRef.current?.focus()
  }, [state.phase])

  const targets = status.data?.modules ?? []
  const unavailable = status.data !== undefined && !status.data.available
  const noTargets = status.data !== undefined && targets.length === 0
  const blocked = unavailable || noTargets

  const submit = (e: FormEvent) => {
    e.preventDefault()
    if (!text.trim() || thinking || blocked) return
    void a.start(text)
  }

  const manualLinks = (
    <div className="flex flex-col gap-2">
      {targets.map((id) => (
        <Link key={id} to="/h/$householdId/$moduleId" params={{ householdId, moduleId: id }} className={linkCls}>{PAGES[id] ?? id}</Link>
      ))}
    </div>
  )

  return (
    <main className="mx-auto flex max-w-md flex-col gap-4 px-4 py-6 pb-24">
      <div className="flex flex-col gap-1">
        <h1 className="text-3xl font-bold tracking-tight">Asistente</h1>
        <p className="text-slate-600">Escribe lo que hay que apuntar y lo reparto en la compra, el calendario y las tareas. Nada se guarda hasta que pulses «Guardar todo».</p>
      </div>

      {status.isError && <ErrorState message={expectedMessage(status.error, { hub: true })} onRetry={() => void status.refetch()} />}
      {noTargets && (
        <div role="alert" className="rounded-2xl border border-amber-200 bg-amber-50 p-4 text-amber-900">
          Activa la lista de la compra, el calendario o las tareas para usar el asistente. Quien gestiona la casa puede hacerlo en «La casa».
        </div>
      )}
      {unavailable && !noTargets && (
        <div role="alert" className="flex flex-col gap-3 rounded-2xl border border-amber-200 bg-amber-50 p-4">
          <p className="text-amber-900">El asistente no está disponible ahora mismo. Mientras tanto, puedes apuntarlo a mano:</p>
          {manualLinks}
          <Button variant="secondary" onClick={() => void status.refetch()} disabled={status.isFetching}>Volver a comprobar</Button>
        </div>
      )}

      <form onSubmit={submit} className="flex flex-col gap-2">
        <label htmlFor={textId} className="font-medium text-slate-800">¿Qué hay que apuntar?</label>
        <textarea
          id={textId}
          value={text}
          maxLength={MAX_TEXT}
          rows={3}
          readOnly={thinking}
          aria-describedby={`${textId}-count`}
          autoComplete="off"
          placeholder="compra leche, el martes dentista a las 17…"
          onChange={(e) => setText(e.target.value)}
          className="min-h-24 rounded-xl border border-slate-300 bg-white p-3 text-base outline-none focus-visible:ring-2 focus-visible:ring-brand-600"
        />
        <p id={`${textId}-count`} className="text-right text-sm text-slate-600">{`${[...text].length}/${MAX_TEXT}`}</p>
        <Button type="submit" disabled={!text.trim() || thinking || blocked}>Proponer</Button>
      </form>

      {state.phase === 'idle' && !blocked && targets.length > 0 && (
        <section className="flex flex-col gap-2">
          <h2 className="font-semibold text-slate-800">Por ejemplo</h2>
          <ul aria-label="Ejemplos" className="flex flex-col gap-2">
            {targets.filter((id) => EXAMPLES[id]).map((id) => (
              <li key={id}>
                <button type="button" onClick={() => setText(EXAMPLES[id]!)}
                  className="min-h-11 w-full rounded-xl border border-dashed border-slate-300 bg-white px-3 text-left text-slate-700 outline-none focus-visible:ring-2 focus-visible:ring-brand-600">
                  {`«${EXAMPLES[id]}»`}
                </button>
              </li>
            ))}
          </ul>
        </section>
      )}

      {thinking && <Thinking startedAt={state.startedAt} onCancel={a.cancel} />}

      {state.phase === 'failed' && (
        <div role="alert" className="flex flex-col gap-3 rounded-2xl border border-red-200 bg-red-50 p-4">
          <p className="text-red-800">{state.failure.message}</p>
          {state.failure.kind === 'unavailable' && manualLinks}
          {(state.failure.kind === 'busy' || state.failure.kind === 'timeout' || state.failure.kind === 'offline') && (
            <Button variant="secondary" disabled={!text.trim()} onClick={() => void a.start(text)}>Reintentar</Button>
          )}
        </div>
      )}

      {state.phase === 'nothing' && (
        <section className="flex flex-col gap-2 rounded-2xl border border-dashed border-slate-300 bg-white p-4">
          <h2 ref={resultRef} tabIndex={-1} className="text-lg font-semibold outline-none">{state.message}</h2>
          <p className="text-slate-600">Prueba a decirlo de otra forma, por ejemplo «compra pan» o «el viernes cena en casa de la abuela».</p>
          <UnclearList items={state.unclear} />
        </section>
      )}

      {state.phase === 'proposal' && (
        <section className="flex flex-col gap-3">
          <h2 ref={resultRef} tabIndex={-1} className="text-xl font-semibold outline-none">Revisa antes de guardar</h2>
          {state.cards.length === 0 ? (
            <p className="text-slate-600">Has quitado todas las propuestas.</p>
          ) : (
            <ul aria-label="Propuestas" className="flex flex-col gap-3">
              {state.cards.map((card, i) => (
                <CardItem key={card.key} card={card} index={i} people={people} disabled={a.saving}
                  error={a.saveError?.key === card.key ? a.saveError.message : undefined}
                  onChange={(patch) => a.updateCard(card.key, patch)}
                  onRemove={() => a.removeCard(card.key, titleOf(card) || 'Sin nombre')} />
              ))}
            </ul>
          )}
          <UnclearList items={state.unclear} />
          {a.saveError && a.saveError.key === undefined && <ErrorState message={a.saveError.message} />}
          <Button onClick={a.saveAll} disabled={state.cards.length === 0 || a.saving}>
            {a.saving ? 'Guardando…' : 'Guardar todo'}
          </Button>
        </section>
      )}

      {state.phase === 'saved' && (
        <Saved created={state.created} householdId={householdId} headingRef={resultRef} onAgain={a.reset} />
      )}

      <p role="status" aria-live="polite" aria-label="Estado del asistente" className="sr-only">{a.said}</p>
    </main>
  )
}

function Thinking({ startedAt, onCancel }: { startedAt: number; onCancel: () => void }) {
  const seconds = useElapsed(startedAt)
  const pct = Math.min(95, Math.round((seconds / EXPECTED_SECONDS) * 100))
  return (
    <section className="flex flex-col gap-3 rounded-2xl border border-slate-200 bg-white p-4">
      <p className="font-semibold">Pensando…</p>
      <div role="progressbar" aria-label="Pensando…" aria-valuemin={0} aria-valuemax={EXPECTED_SECONDS} aria-valuenow={Math.min(seconds, EXPECTED_SECONDS)}
        aria-valuetext={`${seconds} segundos`} className="h-2 overflow-hidden rounded-full bg-slate-200">
        <div className="h-full rounded-full bg-brand-600 transition-[width] duration-1000" style={{ width: `${pct}%` }} />
      </div>
      <p className="text-sm text-slate-600">{`${seconds} s · suele tardar entre 10 y 40 segundos.`}</p>
      <Button variant="secondary" onClick={onCancel}>Cancelar</Button>
    </section>
  )
}

function UnclearList({ items }: { items: Unclear[] }) {
  if (!items.length) return null
  return (
    <div className="flex flex-col gap-1 rounded-2xl bg-slate-100 p-4">
      <h3 className="font-semibold">No lo he apuntado</h3>
      <ul className="flex list-disc flex-col gap-1 pl-5 text-slate-700">
        {items.map((u, i) => (
          <li key={i} className="break-words">{u.text ? `«${u.text}»: ${u.reason}` : u.reason}</li>
        ))}
      </ul>
    </div>
  )
}

function Saved({ created, householdId, headingRef, onAgain }: {
  created: Created[]; householdId: string; headingRef: RefObject<HTMLHeadingElement | null>; onAgain: () => void
}) {
  const byModule = new Map<string, number>()
  for (const c of created) {
    const m = KIND_INFO[c.kind]?.module
    if (m) byModule.set(m, (byModule.get(m) ?? 0) + 1)
  }
  return (
    <section className="flex flex-col gap-3 rounded-2xl border border-emerald-200 bg-emerald-50 p-4">
      <h2 ref={headingRef} tabIndex={-1} className="text-xl font-semibold outline-none">Guardado</h2>
      <ul className="flex flex-col gap-2">
        {[...byModule].map(([id, n]) => (
          <li key={id} className="flex flex-col gap-1">
            <span className="text-slate-800">{`${n} ${WHERE[id]}`}</span>
            <Link to="/h/$householdId/$moduleId" params={{ householdId, moduleId: id }} className={linkCls}>{PAGES[id]}</Link>
          </li>
        ))}
      </ul>
      <Button variant="secondary" onClick={onAgain}>Apuntar otra cosa</Button>
    </section>
  )
}
