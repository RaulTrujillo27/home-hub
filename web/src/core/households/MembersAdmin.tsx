import { useId, useState, type FormEvent } from 'react'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useNavigate } from '@tanstack/react-router'
import { Button } from '../../ui/Button'
import { Field } from '../../ui/form'
import { expectedMessage, isUnexpected } from '../auth/errors'
import { addMember, forgetLastHousehold, keys, memberName, removeMember, type Membership } from './api'

const hubErrors = { throwOnError: (e: Error) => isUnexpected(e, { hub: true }) }
const errorCls = 'text-sm font-medium text-red-700'

/** Owner/platform admin: adds a member by email; the server creates the account if needed. */
export function AddMemberForm({ householdId, onAdded }: { householdId: string; onAdded?: () => void }) {
  const qc = useQueryClient()
  const errorId = useId()
  const titleId = useId()
  const [email, setEmail] = useState('')
  const [name, setName] = useState('')
  const add = useMutation({
    mutationFn: () => addMember(householdId, { email, name }),
    onSuccess: () => {
      setEmail('')
      setName('')
      void qc.invalidateQueries({ queryKey: keys.members(householdId) })
      onAdded?.()
    },
    ...hubErrors,
  })
  const error = add.error ? expectedMessage(add.error, { hub: true }) : null
  const describedBy = error ? errorId : undefined

  function submit(e: FormEvent) {
    e.preventDefault()
    add.mutate()
  }

  return (
    <form onSubmit={submit} noValidate aria-labelledby={titleId} className="flex flex-col gap-4 rounded-2xl border border-slate-200 bg-white p-4">
      <h3 id={titleId} className="font-semibold">Añadir a alguien</h3>
      <Field label="Email" type="email" inputMode="email" autoComplete="off" value={email} onChange={(e) => setEmail(e.target.value)} required aria-describedby={describedBy} />
      <Field label="Nombre" autoComplete="off" value={name} onChange={(e) => setName(e.target.value)} maxLength={100} required aria-describedby={describedBy} />
      {error && <p id={errorId} role="alert" className={errorCls}>{error}</p>}
      {add.data && !add.data.emailSent && <ShareLink message={add.data.message} link={add.data.link} />}
      {add.data?.emailSent && <p role="status" className="text-sm text-slate-700">Miembro añadido. Le hemos enviado un correo de bienvenida.</p>}
      <Button type="submit" disabled={add.isPending}>{add.isPending ? 'Añadiendo…' : 'Añadir miembro'}</Button>
    </form>
  )
}

function ShareLink({ message, link }: { message?: string; link: string }) {
  const id = useId()
  return (
    <div role="status" className="flex flex-col gap-1.5 rounded-xl bg-amber-50 p-3 text-sm text-amber-900">
      <p>{message || 'Miembro añadido, pero no se ha podido enviar el correo.'} Compártele este enlace por otro medio:</p>
      <label htmlFor={id} className="font-medium">Enlace para compartir</label>
      <input id={id} readOnly value={link} onFocus={(e) => e.target.select()} className="min-h-11 rounded-xl border border-amber-300 bg-white px-3 text-base text-slate-900" />
    </div>
  )
}

/** Remove button with an inline, keyboard-usable confirmation step. */
export function RemoveMember({ member, self }: { member: Membership; self: boolean }) {
  const qc = useQueryClient()
  const navigate = useNavigate()
  const errorId = useId()
  const [confirming, setConfirming] = useState(false)
  const name = memberName(member)
  const remove = useMutation({
    mutationFn: () => removeMember(member.household, member.user),
    onSuccess: async () => {
      if (!self) {
        setConfirming(false)
        return qc.invalidateQueries({ queryKey: keys.members(member.household) })
      }
      // The user just left this household: forget it and go back to the selector.
      forgetLastHousehold(member.household)
      await navigate({ to: '/', search: { switch: true }, replace: true })
      qc.removeQueries({ queryKey: keys.household(member.household) })
      return qc.invalidateQueries({ queryKey: ['me'] })
    },
    ...hubErrors,
  })
  const error = remove.error ? expectedMessage(remove.error, { hub: true }) : null

  if (!confirming) {
    return (
      <Button variant="secondary" aria-label={`Quitar a ${name}`} onClick={() => setConfirming(true)} className="self-start">
        Quitar
      </Button>
    )
  }
  return (
    <div role="group" aria-label={`Confirmar quitar a ${name}`} className="flex flex-col gap-2">
      <p className="text-sm">
        {self ? `¿Quitar a ${name} de la casa? Dejarás de tener acceso a ella.` : `¿Quitar a ${name} de la casa? Su cuenta no se borra.`}
      </p>
      {error && <p id={errorId} role="alert" className={errorCls}>{error}</p>}
      <div className="flex flex-wrap gap-2">
        <Button onClick={() => remove.mutate()} disabled={remove.isPending} aria-describedby={error ? errorId : undefined}>
          {remove.isPending ? 'Quitando…' : 'Sí, quitar'}
        </Button>
        <Button variant="secondary" autoFocus onClick={() => { remove.reset(); setConfirming(false) }} disabled={remove.isPending}>
          Cancelar
        </Button>
      </div>
    </div>
  )
}
