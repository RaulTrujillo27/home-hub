import { useId, useState, type FormEvent } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Button } from '../../ui/Button'
import { Field } from '../../ui/form'
import { ErrorState } from '../../ui/ErrorState'
import { Skeleton } from '../../ui/Skeleton'
import { expectedMessage, isUnexpected } from '../auth/errors'
import {
  adminHouseholdsQuery,
  adminKeys,
  createHouseholdCode,
  formatDate,
  householdCodesQuery,
  parseDays,
  revokeHouseholdCode,
  STATUS_LABEL,
  type HouseholdCode,
} from './api'
import { QrCode, SecretLink } from './SecretLink'

const hubErrors = { throwOnError: (e: Error) => isUnexpected(e, { hub: true }) }
const errorCls = 'text-sm font-medium text-red-700'
const card = 'flex flex-col gap-3 rounded-2xl border border-slate-200 bg-white p-4'
const STATUS_CLS: Record<HouseholdCode['status'], string> = {
  active: 'bg-emerald-100 text-emerald-900',
  used: 'bg-slate-200 text-slate-800',
  revoked: 'bg-red-100 text-red-900',
  expired: 'bg-amber-100 text-amber-900',
}

/** Single-use codes that let someone create their own household. */
export function CodesPanel() {
  const q = useQuery(householdCodesQuery())
  const households = useQuery(adminHouseholdsQuery()).data
  const householdName = (id: string) => households?.find((h) => h.id === id)?.name

  return (
    <div className="flex flex-col gap-4">
      <CreateCode />
      <h3 className="text-lg font-semibold">Códigos creados</h3>
      {q.isPending && <Skeleton label="Cargando códigos…" />}
      {q.isError && <ErrorState message={expectedMessage(q.error, { hub: true })} onRetry={() => void q.refetch()} />}
      {q.data?.length === 0 && <p className="text-slate-600">Todavía no has creado códigos.</p>}
      {!!q.data?.length && (
        <ul aria-label="Códigos creados" className="flex flex-col gap-3">
          {q.data.map((c) => <CodeCard key={c.id} code={c} householdName={householdName(c.household)} />)}
        </ul>
      )}
    </div>
  )
}

/**
 * The plain code/link comes back only once: it stays in this mutation's state
 * (gcTime 0) and is dropped on "Ocultar" or when leaving the page.
 */
function CreateCode() {
  const qc = useQueryClient()
  const titleId = useId()
  const [days, setDays] = useState('14')
  const [invalid, setInvalid] = useState(false)
  const create = useMutation({
    mutationFn: (expiresInDays?: number) => createHouseholdCode(expiresInDays),
    gcTime: 0,
    onSuccess: () => qc.invalidateQueries({ queryKey: adminKeys.codes }),
    ...hubErrors,
  })
  const error = invalid ? 'Indica un número de días entre 1 y 90.' : create.error ? expectedMessage(create.error, { hub: true }) : null

  function submit(e: FormEvent) {
    e.preventDefault()
    const parsed = parseDays(days)
    setInvalid(parsed === null)
    if (parsed !== null) create.mutate(parsed)
  }

  if (create.data) {
    const { link, expiresAt } = create.data
    return (
      <section aria-labelledby={titleId} className={`${card} border-amber-300 bg-amber-50 text-amber-950`}>
        <h3 id={titleId} className="font-semibold">Código creado</h3>
        <p className="text-sm">
          Compártelo solo con la persona que va a crear su casa. Sirve una sola vez, caduca el {formatDate(expiresAt, true)} y no se volverá a
          mostrar.
        </p>
        <SecretLink label="Enlace para crear la casa" value={link} />
        <QrCode value={link} label="Código QR del enlace para crear la casa" />
        <Button variant="secondary" onClick={() => create.reset()}>Ocultar enlace y QR</Button>
      </section>
    )
  }

  return (
    <form onSubmit={submit} noValidate aria-labelledby={titleId} className={card}>
      <h3 id={titleId} className="font-semibold">Nuevo código de creación de casa</h3>
      <Field
        label="Caduca en (días)"
        hint="Entre 1 y 90. Por defecto, 14."
        type="number"
        inputMode="numeric"
        min={1}
        max={90}
        value={days}
        onChange={(e) => setDays(e.target.value)}
        error={error}
      />
      <Button type="submit" disabled={create.isPending}>{create.isPending ? 'Creando…' : 'Crear código'}</Button>
    </form>
  )
}

function CodeCard({ code: c, householdName }: { code: HouseholdCode; householdName?: string }) {
  const created = formatDate(c.created, true)
  const facts = [
    `Creado el ${created}`,
    c.status === 'used' ? `Usado el ${formatDate(c.used_at, true)}` : `Caduca el ${formatDate(c.expires_at, true)}`,
    c.household ? `Casa: ${householdName ?? 'creada'}` : '',
  ].filter(Boolean)
  return (
    <li className={card}>
      <p>
        <span className={`rounded-full px-2.5 py-0.5 text-sm font-semibold ${STATUS_CLS[c.status]}`}>{STATUS_LABEL[c.status]}</span>
      </p>
      <ul className="flex flex-col text-sm text-slate-700">
        {facts.map((f) => <li key={f}>{f}</li>)}
      </ul>
      {c.status === 'active' && <RevokeCode id={c.id} created={created} />}
    </li>
  )
}

/** Revoke with an inline, keyboard-usable confirmation step. */
function RevokeCode({ id, created }: { id: string; created: string }) {
  const qc = useQueryClient()
  const errorId = useId()
  const [confirming, setConfirming] = useState(false)
  const revoke = useMutation({
    mutationFn: () => revokeHouseholdCode(id),
    onSuccess: async () => {
      setConfirming(false)
      await qc.invalidateQueries({ queryKey: adminKeys.codes })
    },
    ...hubErrors,
  })
  const error = revoke.error ? expectedMessage(revoke.error, { hub: true }) : null

  if (!confirming) {
    return (
      <Button variant="secondary" className="self-start" aria-label={`Revocar código creado el ${created}`} onClick={() => setConfirming(true)}>
        Revocar
      </Button>
    )
  }
  return (
    <div role="group" aria-label="Confirmar revocar el código" className="flex flex-col gap-2">
      <p className="text-sm">¿Revocar este código? Quien lo tenga ya no podrá crear su casa.</p>
      {error && <p id={errorId} role="alert" className={errorCls}>{error}</p>}
      <div className="flex flex-wrap gap-2">
        <Button onClick={() => revoke.mutate()} disabled={revoke.isPending} aria-describedby={error ? errorId : undefined}>
          {revoke.isPending ? 'Revocando…' : 'Sí, revocar'}
        </Button>
        <Button variant="secondary" autoFocus onClick={() => { revoke.reset(); setConfirming(false) }} disabled={revoke.isPending}>
          Cancelar
        </Button>
      </div>
    </div>
  )
}
