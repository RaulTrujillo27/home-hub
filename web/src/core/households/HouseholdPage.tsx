import { useState, type FormEvent } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { getRouteApi, Link } from '@tanstack/react-router'
import { Button, Field, Select } from '../../ui/form'
import { ErrorNotice, Loading } from '../../ui/states'
import { expectedMessage, isUnexpected } from '../auth/errors'
import { useSession } from '../auth/session'
import { formatBirthday, householdQuery, keys, memberName, membersQuery, updateHousehold } from './api'
import type { Household, HouseholdData, Membership } from './api'
import { AddMemberForm, RemoveMember } from './MembersAdmin'

const route = getRouteApi('/authed/h/$householdId/')
const linkCls = 'flex min-h-11 items-center rounded-xl px-3 font-semibold text-brand-700 outline-none focus-visible:ring-2 focus-visible:ring-brand-600'

/** "La casa": household data and members; owner/platform admin can edit, add and remove (the server enforces it). */
export function HouseholdPage() {
  const { householdId } = route.useParams()
  const user = useSession()!
  const household = useQuery(householdQuery(householdId)).data!
  const members = useQuery(membersQuery(householdId))
  const [editing, setEditing] = useState(false)
  const mine = members.data?.find((m) => m.user === user.id)
  const canManage = user.platform_role === 'admin' || mine?.role === 'owner'
  const data = [['Nombre', household.name], ['Icono', household.icon || '—'], ['Zona horaria', household.timezone], ['Moneda', household.currency]]

  return (
    <main className="mx-auto flex max-w-md flex-col gap-6 px-4 py-6">
      <h1 className="text-3xl font-bold tracking-tight">La casa</h1>
      <section aria-labelledby="household-data" className="flex flex-col gap-3 rounded-2xl border border-slate-200 bg-white p-4">
        <h2 id="household-data" className="text-lg font-semibold">Datos de la casa</h2>
        {editing ? (
          <HouseholdForm household={household} onDone={() => setEditing(false)} />
        ) : (
          <>
            <dl className="grid grid-cols-[auto_1fr] gap-x-4 gap-y-1">
              {data.map(([label, value]) => [
                <dt key={`${label}-t`} className="text-slate-600">{label}</dt>,
                <dd key={label} className="break-all">{value}</dd>,
              ])}
            </dl>
            {canManage && <Button variant="secondary" onClick={() => setEditing(true)}>Editar datos</Button>}
          </>
        )}
      </section>
      <section aria-labelledby="members" className="flex flex-col gap-3">
        <div className="flex items-center justify-between gap-2">
          <h2 id="members" className="text-lg font-semibold">Miembros</h2>
          <Link to="/h/$householdId/profile" params={{ householdId }} className={linkCls}>Editar mi perfil</Link>
        </div>
        {members.isPending && <Loading label="Cargando miembros…" />}
        {members.isError && <ErrorNotice message={expectedMessage(members.error)} onRetry={() => void members.refetch()} />}
        {members.data?.length === 0 && <p className="text-slate-600">No hay miembros que mostrar.</p>}
        <ul className="flex flex-col gap-3">
          {members.data?.map((m) => <MemberCard key={m.id} member={m} self={m.user === user.id} canManage={canManage} />)}
        </ul>
        {canManage && <AddMemberForm householdId={householdId} />}
      </section>
    </main>
  )
}

function MemberCard({ member: m, self, canManage }: { member: Membership; self: boolean; canManage: boolean }) {
  const u = m.expand?.user
  const details = [m.nickname ? u?.name : '', m.relation, m.role === 'owner' ? 'Gestiona la casa' : ''].filter(Boolean)
  const birthday = formatBirthday(u?.birthday ?? '')
  const facts: [string, string[] | null | undefined][] = [
    ['Cumpleaños', birthday ? [birthday] : []],
    ['Alergias', u?.allergies],
    ['No le gusta', u?.dislikes],
  ]
  return (
    <li className="flex gap-3 rounded-2xl border border-slate-200 bg-white p-4">
      <span aria-hidden="true" className="mt-1 size-8 shrink-0 rounded-full border border-slate-200" style={{ background: m.color || '#e2e8f0' }} />
      <div className="flex min-w-0 flex-col gap-1">
        <p className="break-words font-semibold">{`${memberName(m)}${self ? ' (tú)' : ''}`}</p>
        {details.length > 0 && <p className="text-sm text-slate-600">{details.join(' · ')}</p>}
        <dl className="flex flex-col gap-1 text-sm">
          {facts.map(([label, items]) =>
            items?.length ? (
              <div key={label} className="flex flex-wrap gap-1">
                <dt className="text-slate-600">{label}:</dt>
                {items.map((item) => <dd key={item} className="rounded-full bg-slate-100 px-2">{item}</dd>)}
              </div>
            ) : null,
          )}
        </dl>
        {canManage && <RemoveMember member={m} self={self} />}
      </div>
    </li>
  )
}

const timeZones = typeof Intl.supportedValuesOf === 'function' ? Intl.supportedValuesOf('timeZone') : []

function HouseholdForm({ household, onDone }: { household: Household; onDone: () => void }) {
  const qc = useQueryClient()
  const { name, icon, timezone, currency } = household
  const [data, setData] = useState<HouseholdData>({ name, icon, timezone, currency })
  const save = useMutation({
    mutationFn: () => updateHousehold(household.id, data),
    onSuccess: (updated) => {
      qc.setQueryData(keys.household(household.id), updated)
      void qc.invalidateQueries({ queryKey: ['me'] })
      onDone()
    },
    throwOnError: (e) => isUnexpected(e, { hub: true }),
  })
  const set = (field: keyof HouseholdData) => (e: { target: { value: string } }) => setData({ ...data, [field]: e.target.value })
  const zones = timeZones.includes(data.timezone) ? timeZones : [data.timezone, ...timeZones]

  function submit(e: FormEvent) {
    e.preventDefault()
    save.mutate()
  }

  return (
    <form onSubmit={submit} noValidate className="flex flex-col gap-4">
      <Field label="Nombre de la casa" value={data.name} onChange={set('name')} maxLength={100} required />
      <Field label="Icono" hint="Un emoji, por ejemplo 🏠" value={data.icon} onChange={set('icon')} maxLength={32} />
      {timeZones.length > 0 ? (
        <Select label="Zona horaria" value={data.timezone} onChange={set('timezone')}>
          {zones.map((z) => <option key={z}>{z}</option>)}
        </Select>
      ) : (
        <Field label="Zona horaria" hint="Por ejemplo, Europe/Madrid" value={data.timezone} onChange={set('timezone')} />
      )}
      <Field
        label="Moneda"
        hint="Código de 3 letras, por ejemplo EUR"
        value={data.currency}
        onChange={(e) => setData({ ...data, currency: e.target.value.toUpperCase() })}
        maxLength={3}
        autoCapitalize="characters"
      />
      {save.error && <p role="alert" className="text-sm font-medium text-red-700">{expectedMessage(save.error, { hub: true })}</p>}
      <div className="flex gap-2">
        <Button type="submit" disabled={save.isPending} className="flex-1">{save.isPending ? 'Guardando…' : 'Guardar datos'}</Button>
        <Button variant="secondary" onClick={onDone}>Cancelar</Button>
      </div>
    </form>
  )
}
