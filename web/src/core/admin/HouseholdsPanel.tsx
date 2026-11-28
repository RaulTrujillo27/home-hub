import { useId, useState, type FormEvent } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Button } from '../../ui/Button'
import { Field } from '../../ui/form'
import { ErrorState } from '../../ui/ErrorState'
import { Skeleton } from '../../ui/Skeleton'
import { expectedMessage, isUnexpected } from '../auth/errors'
import { keys, type HouseholdData } from '../households/api'
import { AddMemberForm } from '../households/MembersAdmin'
import { TimeZoneField } from '../households/TimeZoneField'
import { adminHouseholdsQuery, adminKeys, createHousehold, formatDate, setMemberRole, type AdminHousehold, type AdminMember } from './api'

const hubErrors = { throwOnError: (e: Error) => isUnexpected(e, { hub: true }) }
const errorCls = 'text-sm font-medium text-red-700'
const card = 'flex flex-col gap-3 rounded-2xl border border-slate-200 bg-white p-4'

/** All households with their members; create households and name/remove owners. */
export function HouseholdsPanel() {
  const q = useQuery(adminHouseholdsQuery())
  const [creating, setCreating] = useState(false)
  const [created, setCreated] = useState('')

  return (
    <div className="flex flex-col gap-4">
      {creating ? (
        <CreateHouseholdForm
          onCancel={() => setCreating(false)}
          onCreated={(name) => {
            setCreating(false)
            setCreated(name)
          }}
        />
      ) : (
        <Button onClick={() => { setCreated(''); setCreating(true) }}>Nueva casa</Button>
      )}
      {created && <p role="status" className="rounded-xl bg-emerald-50 p-3 text-emerald-900">Casa «{created}» creada.</p>}
      {q.isPending && <Skeleton label="Cargando casas…" />}
      {q.isError && <ErrorState message={expectedMessage(q.error, { hub: true })} onRetry={() => void q.refetch()} />}
      {q.data?.length === 0 && <p className="text-slate-600">Todavía no hay casas.</p>}
      {!!q.data?.length && (
        <ul aria-label="Casas" className="flex flex-col gap-3">
          {q.data.map((h) => <HouseholdCard key={h.id} household={h} />)}
        </ul>
      )}
    </div>
  )
}

const EMPTY: HouseholdData = { name: '', icon: '', timezone: 'Europe/Madrid', currency: 'EUR' }

function CreateHouseholdForm({ onCancel, onCreated }: { onCancel: () => void; onCreated: (name: string) => void }) {
  const qc = useQueryClient()
  const titleId = useId()
  const [data, setData] = useState<HouseholdData>(EMPTY)
  const create = useMutation({
    mutationFn: () => createHousehold(data),
    onSuccess: (h) => {
      void qc.invalidateQueries({ queryKey: adminKeys.all })
      onCreated(h.name)
    },
    ...hubErrors,
  })
  const set = (field: keyof HouseholdData) => (e: { target: { value: string } }) => setData({ ...data, [field]: e.target.value })
  const error = create.error ? expectedMessage(create.error, { hub: true }) : null

  function submit(e: FormEvent) {
    e.preventDefault()
    create.mutate()
  }

  return (
    <form onSubmit={submit} noValidate aria-labelledby={titleId} className={card}>
      <h3 id={titleId} className="font-semibold">Nueva casa</h3>
      <Field label="Nombre de la casa" value={data.name} onChange={set('name')} maxLength={100} required />
      <Field label="Icono" hint="Opcional. Un emoji, por ejemplo 🏠" value={data.icon} onChange={set('icon')} maxLength={32} />
      <TimeZoneField value={data.timezone} onChange={set('timezone')} />
      <Field
        label="Moneda"
        hint="Código de 3 letras, por ejemplo EUR"
        value={data.currency}
        onChange={(e) => setData({ ...data, currency: e.target.value.toUpperCase() })}
        maxLength={3}
        autoCapitalize="characters"
      />
      {error && <p role="alert" className={errorCls}>{error}</p>}
      <div className="flex gap-2">
        <Button type="submit" disabled={create.isPending} className="flex-1">{create.isPending ? 'Creando…' : 'Crear casa'}</Button>
        <Button variant="secondary" onClick={onCancel} disabled={create.isPending}>Cancelar</Button>
      </div>
    </form>
  )
}

function HouseholdCard({ household: h }: { household: AdminHousehold }) {
  const qc = useQueryClient()
  const [adding, setAdding] = useState(false)
  const titleId = useId()
  return (
    <li aria-labelledby={titleId} className={card}>
      <div className="flex flex-col gap-0.5">
        <h3 id={titleId} className="flex items-center gap-2 break-words text-lg font-semibold">
          <span aria-hidden="true">{h.icon || '🏠'}</span>
          {h.name}
        </h3>
        <p className="text-sm text-slate-600">{`${h.timezone} · ${h.currency}`}</p>
        <p className="text-sm text-slate-600">Creada el {formatDate(h.created)}</p>
      </div>
      {h.members.length === 0 ? (
        <p className="text-sm text-slate-600">Sin miembros.</p>
      ) : (
        <ul aria-label={`Miembros de ${h.name}`} className="flex flex-col divide-y divide-slate-100">
          {h.members.map((m) => <MemberRow key={m.userId} householdId={h.id} member={m} />)}
        </ul>
      )}
      {adding ? (
        <>
          <AddMemberForm householdId={h.id} onAdded={() => void qc.invalidateQueries({ queryKey: adminKeys.all })} />
          <Button variant="secondary" onClick={() => setAdding(false)}>Cerrar</Button>
        </>
      ) : (
        <Button variant="secondary" aria-label={`Añadir miembro a ${h.name}`} onClick={() => setAdding(true)}>Añadir miembro</Button>
      )}
    </li>
  )
}

function MemberRow({ householdId, member: m }: { householdId: string; member: AdminMember }) {
  const qc = useQueryClient()
  const errorId = useId()
  const name = m.nickname || m.name || m.email
  const owner = m.role === 'owner'
  const change = useMutation({
    mutationFn: () => setMemberRole(householdId, m.userId, owner ? 'member' : 'owner'),
    onSuccess: () =>
      Promise.all([
        qc.invalidateQueries({ queryKey: adminKeys.all }),
        qc.invalidateQueries({ queryKey: keys.household(householdId) }),
      ]),
    ...hubErrors,
  })
  const error = change.error ? expectedMessage(change.error, { hub: true }) : null
  return (
    <li className="flex flex-col gap-2 py-3">
      <div className="min-w-0">
        <p className="break-words font-medium">
          {name}
          {m.nickname && m.name && m.nickname !== m.name ? <span className="font-normal text-slate-600"> ({m.name})</span> : null}
          {owner && <span className="ml-2 rounded-full bg-brand-600/10 px-2 text-sm text-brand-700">Owner</span>}
        </p>
        <p className="break-all text-sm text-slate-600">{m.email}</p>
      </div>
      {error && <p id={errorId} role="alert" className={errorCls}>{error}</p>}
      <Button
        variant="secondary"
        className="self-start"
        aria-label={`${owner ? 'Quitar owner a' : 'Nombrar owner a'} ${name}`}
        aria-describedby={error ? errorId : undefined}
        disabled={change.isPending}
        onClick={() => change.mutate()}
      >
        {change.isPending ? 'Guardando…' : owner ? 'Quitar owner' : 'Nombrar owner'}
      </Button>
    </li>
  )
}
