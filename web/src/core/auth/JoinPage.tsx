import { useState, type FormEvent } from 'react'
import { useMutation } from '@tanstack/react-query'
import { Link, useNavigate } from '@tanstack/react-router'
import { pb } from '../../lib/pb'
import { Button } from '../../ui/Button'
import { AuthLayout, Field } from '../../ui/form'
import { CodeForm } from './CodeForm'
import { expectedMessage, isUnexpected } from './errors'
import { normalizeEmail, requestCode } from './otp'
import { forgetHashSecret, takeHashSecret } from './session'

const timezone = Intl.DateTimeFormat().resolvedOptions().timeZone || 'Europe/Madrid'
const currency = 'EUR'

type Form = { email: string; name: string; household: string }

/** Path B: redeem a household-creation code, then log in with an emailed code. */
async function joinAndRequestCode(code: string, form: Form): Promise<string | null> {
  const email = normalizeEmail(form.email)
  await pb.send('/api/hub/join', {
    method: 'POST',
    body: { code, email, name: form.name.trim(), household: { name: form.household.trim(), icon: '', timezone, currency } },
  })
  forgetHashSecret() // single use: never resend it
  try {
    return await requestCode(email)
  } catch (err) {
    if (isUnexpected(err)) throw err
    return null // the household exists; the user can still log in from /login
  }
}

export function JoinPage() {
  const [code] = useState(takeHashSecret)
  const navigate = useNavigate()
  const [form, setForm] = useState<Form>({ email: '', name: '', household: '' })
  const join = useMutation({
    mutationFn: () => joinAndRequestCode(code, form),
    throwOnError: (e) => isUnexpected(e, { hub: true }),
  })
  const set = (key: keyof Form) => (e: { target: { value: string } }) => setForm({ ...form, [key]: e.target.value })

  if (!code && !join.isSuccess) {
    return (
      <AuthLayout title="Crear tu casa">
        <p className="text-slate-700">
          Este enlace no está completo. Pide a quien te lo dio que te envíe uno nuevo y ábrelo tal cual.
        </p>
        <Link to="/login" className="inline-flex min-h-11 items-center font-semibold text-brand-600 underline">
          Ya tengo cuenta: entrar
        </Link>
      </AuthLayout>
    )
  }

  if (join.isSuccess) {
    return (
      <AuthLayout title="¡Casa creada!">
        {join.data ? (
          <CodeForm email={normalizeEmail(form.email)} otpId={join.data} onSuccess={() => navigate({ to: '/', replace: true })} />
        ) : (
          <>
            <p className="text-slate-700">Tu casa está lista. Entra con tu email para empezar.</p>
            <Link to="/login" className="inline-flex min-h-11 items-center font-semibold text-brand-600 underline">
              Ir a entrar
            </Link>
          </>
        )}
      </AuthLayout>
    )
  }

  function submit(e: FormEvent) {
    e.preventDefault()
    join.mutate()
  }

  const error = expectedMessage(join.error, { hub: true })
  const incomplete = !form.email.trim() || !form.name.trim() || !form.household.trim()

  return (
    <AuthLayout title="Crear tu casa">
      <form onSubmit={submit} noValidate className="flex flex-col gap-4">
        <Field label="Tu email" type="email" name="email" autoComplete="email" required value={form.email} onChange={set('email')} />
        <Field label="Tu nombre" name="name" autoComplete="given-name" required maxLength={100} value={form.name} onChange={set('name')} />
        <Field
          label="Nombre de la casa"
          name="household"
          required
          maxLength={100}
          value={form.household}
          onChange={set('household')}
          hint={`Zona horaria ${timezone} · moneda ${currency}. Podrás cambiarlas en los ajustes de la casa.`}
        />
        {error && (
          <p role="alert" className="rounded-xl bg-red-50 p-3 text-sm font-medium text-red-700">
            {error}
          </p>
        )}
        <Button type="submit" disabled={join.isPending || incomplete}>
          {join.isPending ? 'Creando…' : 'Crear mi casa'}
        </Button>
      </form>
    </AuthLayout>
  )
}
