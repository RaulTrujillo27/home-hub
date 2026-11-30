import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Button } from '../../ui/Button'
import { EmptyState } from '../../ui/EmptyState'
import { ErrorState } from '../../ui/ErrorState'
import { Field, Select } from '../../ui/form'
import { Skeleton } from '../../ui/Skeleton'
import { MAX_RANGE_DAYS, mealsErrorMessage, previewQuery, type Preview, type ShoppingLine } from './api'
import { daysBetween, isDay } from './days'
import { sentText, useSendToShopping } from './hooks'
import { formatAmount } from './scale'

type Props = { householdId: string; from: string; to: string; onDone: (said: string) => void; onCancel: () => void }

/** Problem with the range (D4: 1 to 14 days), or null. */
function rangeProblem(from: string, to: string): string | null {
  if (!isDay(from) || !isDay(to)) return 'Elige las dos fechas.'
  const days = daysBetween(from, to) + 1
  if (days < 1 || days > MAX_RANGE_DAYS) return `El periodo debe ser de 1 a ${MAX_RANGE_DAYS} días.`
  return null
}

/** "200 g", "2 diente" or '' (the server's numbers, as they are). */
const amount = (l: ShoppingLine) => (l.quantity === null ? '' : [formatAmount(l.quantity), l.unit].filter(Boolean).join(' '))

/**
 * "Mandar a la compra" (D4, D5): range (the visible week by default), the
 * destination list when there are several, and the aggregated ingredients
 * with a box each; what is already pending in the list comes unchecked.
 */
export function ShoppingSheet({ householdId, from: initialFrom, to: initialTo, onDone, onCancel }: Props) {
  const [from, setFrom] = useState(initialFrom)
  const [to, setTo] = useState(initialTo)
  const [list, setList] = useState('')
  const problem = rangeProblem(from, to)

  return (
    <div className="flex flex-col gap-4">
      <div className="grid grid-cols-2 gap-2">
        <Field label="Desde" type="date" value={from} onChange={(e) => setFrom(e.target.value)} />
        <Field label="Hasta" type="date" value={to} onChange={(e) => setTo(e.target.value)} />
      </div>
      {problem ? (
        <>
          <p role="alert" className="text-sm font-medium text-red-700">{problem}</p>
          <Button variant="ghost" onClick={onCancel}>Cancelar</Button>
        </>
      ) : (
        <PreviewPart
          key={`${from}|${to}|${list}`}
          householdId={householdId}
          from={from}
          to={to}
          list={list}
          onList={setList}
          onDone={onDone}
          onCancel={onCancel}
        />
      )}
    </div>
  )
}

type PartProps = {
  householdId: string
  from: string
  to: string
  list: string
  onList: (id: string) => void
  onDone: (said: string) => void
  onCancel: () => void
}

/** Remounted per range and list, so the boxes start again from the new preview. */
function PreviewPart({ householdId, from, to, list, onList, onDone, onCancel }: PartProps) {
  const q = useQuery(previewQuery(householdId, from, to, list))

  if (q.isPending) return <Skeleton label="Juntando los ingredientes…" />
  if (q.isError) return <ErrorState message={mealsErrorMessage(q.error, { hub: true })} onRetry={() => void q.refetch()} />
  return <Choose householdId={householdId} preview={q.data} list={list} onList={onList} onDone={onDone} onCancel={onCancel} />
}

type ChooseProps = Omit<PartProps, 'from' | 'to'> & { preview: Preview }

function Choose({ householdId, preview, list, onList, onDone, onCancel }: ChooseProps) {
  const send = useSendToShopping(householdId)
  // Everything checked except what is already pending in the list (D4).
  const [checked, setChecked] = useState(() => new Set(preview.items.filter((i) => !i.in_list).map((i) => i.key)))
  const chosen = preview.items.filter((i) => checked.has(i.key))
  const target = preview.list
  const tooMany = chosen.length > preview.max_items
  const error = send.error ? mealsErrorMessage(send.error, { hub: true }) : null

  function toggle(key: string) {
    const next = new Set(checked)
    if (next.has(key)) next.delete(key)
    else next.add(key)
    setChecked(next)
  }

  function submit() {
    const items = chosen.map(({ name, quantity, unit, note }) => ({ name, quantity, unit, note }))
    send.mutate(
      { list: target?.id ?? '', items },
      { onSuccess: (res) => onDone(sentText(res.added, res.list?.name ?? target?.name ?? 'Súper')) },
    )
  }

  return (
    <>
      {preview.lists.length > 1 ? (
        <Select label="Lista" value={list || target?.id || ''} onChange={(e) => onList(e.target.value)}>
          {preview.lists.map((l) => <option key={l.id} value={l.id}>{l.name}</option>)}
        </Select>
      ) : (
        <p className="text-slate-700">{`Irán a «${target?.name ?? 'Súper'}».`}</p>
      )}

      {!preview.items.length ? (
        <EmptyState icon="🧺" title="No hay ingredientes que mandar" level={3}>
          En estas fechas no hay platos con receta, o sus recetas no tienen ingredientes.
        </EmptyState>
      ) : (
        <fieldset className="flex flex-col gap-1.5">
          <legend className="mb-1.5 font-medium text-slate-800">Desmarca lo que ya tienes en casa</legend>
          <ul className="flex flex-col gap-1.5">
            {preview.items.map((i) => {
              const qty = amount(i)
              return (
                <li key={i.key}>
                  <label className="flex min-h-11 cursor-pointer items-start gap-3 rounded-xl border border-slate-200 bg-white p-2 has-[:focus-visible]:ring-2 has-[:focus-visible]:ring-brand-600">
                    <input
                      type="checkbox"
                      className="mt-0.5 size-6 shrink-0 accent-brand-600"
                      checked={checked.has(i.key)}
                      onChange={() => toggle(i.key)}
                      aria-label={`Mandar ${i.name}${qty ? ` (${qty})` : ''}`}
                    />
                    <span className="flex min-w-0 flex-1 flex-col">
                      <span className="break-words font-semibold">
                        {i.name}
                        {qty && <span className="font-normal text-slate-700">{` · ${qty}`}</span>}
                      </span>
                      {i.note && <span className="text-sm text-slate-600">{i.note}</span>}
                      {i.in_list && <span className="text-sm font-semibold text-amber-800">Ya en la lista</span>}
                    </span>
                  </label>
                </li>
              )
            })}
          </ul>
        </fieldset>
      )}

      {tooMany && (
        <p role="alert" className="text-sm font-medium text-red-700">
          {`Se pueden mandar como máximo ${preview.max_items} productos a la vez; desmarca algunos o acorta el periodo.`}
        </p>
      )}
      {error && <p role="alert" className="text-sm font-medium text-red-700">{error}</p>}
      <div className="flex flex-col gap-2">
        {preview.items.length > 0 && (
          <Button disabled={!chosen.length || tooMany || send.isPending} onClick={submit}>
            {send.isPending ? 'Mandando…' : chosen.length === 1 ? 'Mandar 1 producto' : `Mandar ${chosen.length} productos`}
          </Button>
        )}
        <Button variant="ghost" onClick={onCancel}>Cancelar</Button>
      </div>
    </>
  )
}
