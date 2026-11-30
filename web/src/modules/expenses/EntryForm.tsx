import { useState, type FormEvent } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Button } from '../../ui/Button'
import { Field, Select } from '../../ui/form'
import { useMembership, usePerson } from '../contract'
import { categoriesQuery, expensesErrorMessage, MAX_DESCRIPTION, type Entry } from './api'
import { ENTRY_GONE, useDeleteEntry, useHouseholdMoney, useSaveEntry } from './hooks'
import { centsToInput, currencySymbol, formatMoney, parseAmount } from './money'
import { localDay, noonUtc, todayIn } from './period'

type Props = { householdId: string; entry: Entry | null; onDone: (said: string) => void; onCancel: () => void }

type Problems = Partial<Record<'amount' | 'description' | 'category' | 'date', string>>

/** Add (entry = null) or edit an entry; deleting asks first. Errors inline. */
export function EntryForm({ householdId, entry, onDone, onCancel }: Props) {
  const { timeZone, currency } = useHouseholdMoney(householdId)
  const { userId, members } = useMembership(householdId)
  const person = usePerson(householdId)
  const categories = useQuery(categoriesQuery(householdId))
  const [amount, setAmount] = useState(entry ? centsToInput(entry.amount) : '')
  const [description, setDescription] = useState(entry?.description ?? '')
  const [category, setCategory] = useState(entry?.category ?? '')
  const [day, setDay] = useState(entry ? localDay(entry.date, timeZone) : todayIn(timeZone))
  const [paidBy, setPaidBy] = useState(entry ? entry.paid_by : userId)
  const [problems, setProblems] = useState<Problems>({})
  const [confirming, setConfirming] = useState(false)
  const save = useSaveEntry(householdId, entry)

  const chosenCategory = category || categories.data?.[0]?.id || ''
  const error = save.error ? expensesErrorMessage(save.error, { notFound: ENTRY_GONE }) : null
  const memberIds = new Set((members.data ?? []).map((m) => m.user))
  const formerPayer = entry?.paid_by && members.data && !memberIds.has(entry.paid_by) ? entry.paid_by : ''

  function submit(e: FormEvent) {
    e.preventDefault()
    const parsed = parseAmount(amount)
    const text = description.trim()
    const found: Problems = {}
    if ('error' in parsed) found.amount = parsed.error
    if (!text) found.description = 'Escribe una descripción.'
    if (!chosenCategory) found.category = 'Elige una categoría.'
    if (!day) found.date = 'Elige la fecha.'
    setProblems(found)
    if (Object.keys(found).length || 'error' in parsed) return
    save.mutate(
      { amount: parsed.cents, description: text, category: chosenCategory, date: noonUtc(day, timeZone), paid_by: paidBy },
      { onSuccess: () => onDone('Gasto guardado.') },
    )
  }

  if (entry && confirming) {
    return <ConfirmDelete householdId={householdId} entry={entry} currency={currency} onBack={() => setConfirming(false)} onDone={onDone} />
  }

  return (
    <form onSubmit={submit} noValidate className="flex flex-col gap-4">
      <Field
        label={`Importe (${currencySymbol(currency)})`}
        value={amount}
        onChange={(e) => setAmount(e.target.value)}
        inputMode="decimal"
        autoComplete="off"
        placeholder="12,50"
        autoFocus
        error={problems.amount}
      />
      <Field
        label="Descripción"
        value={description}
        onChange={(e) => setDescription(e.target.value)}
        maxLength={MAX_DESCRIPTION}
        placeholder="Mercadona, luz de noviembre…"
        error={problems.description}
      />
      <Select label="Categoría" value={chosenCategory} onChange={(e) => setCategory(e.target.value)} disabled={!categories.data?.length}>
        {!categories.data && <option value="">{categories.isError ? 'No se han podido cargar' : 'Cargando…'}</option>}
        {categories.data?.map((c) => (
          <option key={c.id} value={c.id}>{`${c.icon ? `${c.icon} ` : ''}${c.name}`}</option>
        ))}
      </Select>
      {problems.category && <p role="alert" className="text-sm font-medium text-red-700">{problems.category}</p>}
      {categories.isError && (
        <p role="alert" className="text-sm font-medium text-red-700">{expensesErrorMessage(categories.error, { hub: true })}</p>
      )}
      <Field label="Fecha" type="date" value={day} onChange={(e) => setDay(e.target.value)} error={problems.date} />
      <Select label="Pagado por" value={paidBy} onChange={(e) => setPaidBy(e.target.value)}>
        {members.data?.map((m) => (
          <option key={m.user} value={m.user}>{person(m.user).name}</option>
        ))}
        {formerPayer && <option value={formerPayer}>Antiguo miembro</option>}
        <option value="">Sin indicar</option>
      </Select>
      {error && <p role="alert" className="text-sm font-medium text-red-700">{error}</p>}
      <div className="flex gap-2">
        <Button type="submit" disabled={save.isPending || !categories.data} className="flex-1">
          {save.isPending ? 'Guardando…' : entry ? 'Guardar cambios' : 'Guardar'}
        </Button>
        <Button variant="secondary" onClick={onCancel} disabled={save.isPending}>Cancelar</Button>
      </div>
      {entry && (
        <Button variant="ghost" className="self-start text-red-700" onClick={() => setConfirming(true)} disabled={save.isPending}>
          Borrar gasto
        </Button>
      )}
    </form>
  )
}

type ConfirmProps = { householdId: string; entry: Entry; currency: string; onBack: () => void; onDone: (said: string) => void }

function ConfirmDelete({ householdId, entry, currency, onBack, onDone }: ConfirmProps) {
  const remove = useDeleteEntry(householdId, entry)
  const error = remove.error ? expensesErrorMessage(remove.error, { notFound: ENTRY_GONE }) : null
  return (
    <div className="flex flex-col gap-4">
      <p className="text-slate-800">{`¿Borrar «${entry.description}» de ${formatMoney(entry.amount, currency)}?`}</p>
      {error && <p role="alert" className="text-sm font-medium text-red-700">{error}</p>}
      <div className="flex gap-2">
        <Button variant="danger" className="flex-1" disabled={remove.isPending} onClick={() => remove.mutate(undefined, { onSuccess: () => onDone('Gasto borrado.') })}>
          {remove.isPending ? 'Borrando…' : 'Sí, borrar'}
        </Button>
        <Button variant="secondary" onClick={onBack} disabled={remove.isPending} autoFocus>No, volver</Button>
      </div>
    </div>
  )
}
