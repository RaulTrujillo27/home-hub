import { useState, type FormEvent } from 'react'
import { useMutation } from '@tanstack/react-query'
import { useNavigate, useSearch } from '@tanstack/react-router'
import { Button } from '../../ui/Button'
import { AuthLayout, Field } from '../../ui/form'
import { CodeForm } from './CodeForm'
import { expectedMessage, isUnexpected } from './errors'
import { normalizeEmail, requestCode } from './otp'
import { safeRedirect } from './session'

export function LoginPage() {
  const { redirect } = useSearch({ from: '/login' })
  const navigate = useNavigate()
  const [email, setEmail] = useState('')
  const [otpId, setOtpId] = useState<string | null>(null)

  const send = useMutation({ mutationFn: requestCode, onSuccess: setOtpId, throwOnError: (e) => isUnexpected(e) })

  function submit(e: FormEvent) {
    e.preventDefault()
    const clean = normalizeEmail(email)
    setEmail(clean)
    send.mutate(clean)
  }

  return (
    <AuthLayout title="Entrar">
      {otpId ? (
        <CodeForm
          email={email}
          otpId={otpId}
          onSuccess={() => navigate({ href: safeRedirect(redirect), replace: true })}
          onChangeEmail={() => {
            send.reset()
            setOtpId(null)
          }}
        />
      ) : (
        <form onSubmit={submit} noValidate className="flex flex-col gap-4">
          <p className="text-slate-700">Te enviaremos un código por email. No necesitas contraseña.</p>
          <Field
            label="Tu email"
            type="email"
            name="email"
            autoComplete="email"
            inputMode="email"
            required
            autoFocus
            value={email}
            onChange={(e) => setEmail(e.target.value)}
            error={expectedMessage(send.error)}
          />
          <Button type="submit" disabled={send.isPending || email.trim() === ''}>
            {send.isPending ? 'Enviando…' : 'Enviarme un código'}
          </Button>
        </form>
      )}
    </AuthLayout>
  )
}
