import { useId, useState, type FormEvent } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { getRouteApi, Link } from '@tanstack/react-router'
import { Button } from '../../ui/Button'
import { Field } from '../../ui/form'
import { ErrorState } from '../../ui/ErrorState'
import { Skeleton } from '../../ui/Skeleton'
import { expectedMessage, isUnexpected } from '../auth/errors'
import { useSession } from '../auth/session'
import { NoticesSection } from '../push/NoticesSection'
import { keys, membersQuery, profileErrorMessage, updateGlobalProfile, updateMemberProfile, type GlobalProfile, type Membership } from './api'

const route = getRouteApi('/authed/h/$householdId/profile')
const card = 'flex flex-col gap-4 rounded-2xl border border-slate-200 bg-white p-4'
const focus = 'outline-none focus-visible:ring-2 focus-visible:ring-brand-600'
// Each color has a text label: color is never the only cue.
const PALETTE = Object.entries({
  'Sin color': '',
  Rojo: '#DC2626',
  Naranja: '#EA580C',
  Ámbar: '#D97706',
  Verde: '#16A34A',
  Turquesa: '#0D9488',
  Azul: '#2563EB',
  Violeta: '#7C3AED',
  Rosa: '#DB2777',
}).map(([label, value]) => ({ label, value }))

/** /h/$householdId/profile: global profile (all households), this household's profile and notices (all households). */
export function ProfilePage() {
  const { householdId } = route.useParams()
  const user = useSession()!
  const members = useQuery(membersQuery(householdId))
  const mine = members.data?.find((m) => m.user === user.id)
  return (
    <main className="mx-auto flex max-w-md flex-col gap-6 px-4 py-6">
      <div className="flex flex-col gap-1">
        <Link to="/h/$householdId" params={{ householdId }} className={`flex min-h-11 items-center self-start font-semibold text-brand-700 ${focus}`}>
          ← La casa
        </Link>
        <h1 className="text-3xl font-bold tracking-tight">Mi perfil</h1>
      </div>
      <GlobalProfileForm />
      {members.isPending && <Skeleton label="Cargando tu perfil en esta casa…" />}
      {members.isError && <ErrorState message={expectedMessage(members.error)} onRetry={() => void members.refetch()} />}
      {mine && <MemberProfileForm membership={mine} />}
      <NoticesSection />
    </main>
  )
}

function GlobalProfileForm() {
  const user = useSession()!
  const qc = useQueryClient()
  const [p, setP] = useState<GlobalProfile>({
    name: user.name ?? '',
    birthday: typeof user.birthday === 'string' ? user.birthday.slice(0, 10) : '',
    allergies: user.allergies ?? [],
    dislikes: user.dislikes ?? [],
  })
  const save = useMutation({
    mutationFn: () => updateGlobalProfile(user.id, p),
    onSuccess: () => qc.invalidateQueries({ queryKey: ['household'] }),
    throwOnError: (e) => profileErrorMessage(e) === null,
  })
  function submit(e: FormEvent) {
    e.preventDefault()
    save.mutate()
  }
  return (
    <form onSubmit={submit} noValidate className={card} aria-labelledby="global-profile">
      <div>
        <h2 id="global-profile" className="text-lg font-semibold">Sobre ti</h2>
        <p className="text-sm text-slate-600">Lo ven los miembros de todas tus casas.</p>
      </div>
      <Field label="Tu nombre" autoComplete="name" maxLength={100} value={p.name} onChange={(e) => setP({ ...p, name: e.target.value })} />
      <Field label="Cumpleaños" type="date" autoComplete="bday" value={p.birthday} onChange={(e) => setP({ ...p, birthday: e.target.value })} />
      <TagInput label="Alergias" values={p.allergies} onChange={(allergies) => setP({ ...p, allergies })} />
      <TagInput label="No me gusta" values={p.dislikes} onChange={(dislikes) => setP({ ...p, dislikes })} />
      <SaveFeedback error={profileErrorMessage(save.error)} saved={save.isSuccess} savedText="Perfil guardado" />
      <Button type="submit" disabled={save.isPending}>{save.isPending ? 'Guardando…' : 'Guardar perfil'}</Button>
    </form>
  )
}

function MemberProfileForm({ membership: m }: { membership: Membership }) {
  const qc = useQueryClient()
  const [p, setP] = useState({ nickname: m.nickname, relation: m.relation, color: m.color.toUpperCase() })
  const options = PALETTE.some((c) => c.value === p.color) ? PALETTE : [...PALETTE, { label: `Personalizado (${p.color})`, value: p.color }]
  const save = useMutation({
    mutationFn: () => updateMemberProfile(m.household, p),
    onSuccess: () => qc.invalidateQueries({ queryKey: keys.members(m.household) }),
    throwOnError: (e) => isUnexpected(e, { hub: true }),
  })
  function submit(e: FormEvent) {
    e.preventDefault()
    save.mutate()
  }
  return (
    <form onSubmit={submit} noValidate className={card} aria-labelledby="member-profile">
      <div>
        <h2 id="member-profile" className="text-lg font-semibold">En esta casa</h2>
        <p className="text-sm text-slate-600">Solo se ve en esta casa.</p>
      </div>
      <Field label="Apodo" maxLength={50} value={p.nickname} onChange={(e) => setP({ ...p, nickname: e.target.value })} />
      <Field
        label="Relación"
        hint="Por ejemplo: madre, abuelo, compañera de piso"
        maxLength={50}
        value={p.relation}
        onChange={(e) => setP({ ...p, relation: e.target.value })}
      />
      <fieldset>
        <legend className="mb-1.5 font-medium text-slate-800">Color</legend>
        <div className="grid grid-cols-2 gap-2">
          {options.map((c) => (
            <label
              key={c.value}
              className="flex min-h-11 items-center gap-2 rounded-xl border border-slate-300 px-3 has-[:checked]:border-brand-600 has-[:checked]:bg-slate-50 has-[:focus-visible]:ring-2 has-[:focus-visible]:ring-brand-600"
            >
              <input type="radio" name="color" checked={p.color === c.value} onChange={() => setP({ ...p, color: c.value })} className="size-4 accent-brand-600" />
              <span aria-hidden="true" className="size-5 shrink-0 rounded-full border border-slate-300" style={{ background: c.value || 'transparent' }} />
              <span className="min-w-0 break-words">{c.label}</span>
            </label>
          ))}
        </div>
      </fieldset>
      <SaveFeedback error={expectedMessage(save.error, { hub: true })} saved={save.isSuccess} savedText="Perfil de la casa guardado" />
      <Button type="submit" disabled={save.isPending}>{save.isPending ? 'Guardando…' : 'Guardar en esta casa'}</Button>
    </form>
  )
}

function SaveFeedback({ error, saved, savedText }: { error: string | null; saved: boolean; savedText: string }) {
  if (error) return <p role="alert" className="text-sm font-medium text-red-700">{error}</p>
  return <p role="status" className="text-sm font-medium text-green-700">{saved ? savedText : ''}</p>
}

/** Short list editor: type an item, add it with the button or Enter, remove each chip. */
function TagInput({ label, values, onChange }: { label: string; values: string[]; onChange: (v: string[]) => void }) {
  const id = useId()
  const [draft, setDraft] = useState('')
  function add() {
    const v = draft.trim()
    if (v && !values.includes(v) && values.length < 30) onChange([...values, v])
    setDraft('')
  }
  return (
    <div className="flex flex-col gap-1.5">
      <label htmlFor={id} className="font-medium text-slate-800">{label}</label>
      <div className="flex gap-2">
        <input
          id={id}
          value={draft}
          maxLength={50}
          onChange={(e) => setDraft(e.target.value)}
          onKeyDown={(e) => {
            if (e.key !== 'Enter') return
            e.preventDefault()
            add()
          }}
          className={`min-h-11 min-w-0 flex-1 rounded-xl border border-slate-300 bg-white px-3 text-base ${focus}`}
        />
        <Button variant="secondary" onClick={add} disabled={!draft.trim()} aria-label={`Añadir a ${label}`}>Añadir</Button>
      </div>
      {values.length > 0 && (
        <ul className="flex flex-wrap gap-2">
          {values.map((v) => (
            <li key={v} className="flex items-center rounded-full bg-slate-100 pl-3">
              <span className="break-all">{v}</span>
              <button
                type="button"
                aria-label={`Quitar ${v}`}
                onClick={() => onChange(values.filter((x) => x !== v))}
                className={`min-h-11 min-w-11 rounded-full text-lg text-slate-600 ${focus}`}
              >
                ×
              </button>
            </li>
          ))}
        </ul>
      )}
    </div>
  )
}
