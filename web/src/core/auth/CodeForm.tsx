import { useState, type FormEvent } from 'react'
import { useMutation } from '@tanstack/react-query'
import { Button } from '../../ui/Button'
import { Field } from '../../ui/form'
import { expectedMessage, isUnexpected } from './errors'
import { requestCode, verifyCode } from './otp'

type Props = {
  email: string
  otpId: string
  onSuccess: () => void
  onChangeEmail?: () => void
}

/** Second login step: the 6-digit code sent by email, with resend. */
export function CodeForm({ email, otpId: firstOtpId, onSuccess, onChangeEmail }: Props) {
  const [otpId, setOtpId] = useState(firstOtpId)
  const [code, setCode] = useState('')
  const [resent, setResent] = useState(false)

  const verify = useMutation({ mutationFn: () => verifyCode(otpId, code), onSuccess, throwOnError: (e) => isUnexpected(e) })
  const resend = useMutation({
    mutationFn: () => requestCode(email),
    onMutate: () => verify.reset(),
    onSuccess: (id) => {
      setOtpId(id)
      setCode('')
      setResent(true)
    },
    throwOnError: (e) => isUnexpected(e),
  })

  const error = expectedMessage(verify.error) ?? expectedMessage(resend.error)

  function submit(e: FormEvent) {
    e.preventDefault()
    verify.mutate()
  }

  return (
    <form onSubmit={submit} noValidate className="flex flex-col gap-4">
      <p className="text-slate-700" aria-live="polite">
        {resent ? 'Te hemos enviado un código nuevo a ' : 'Si hay una cuenta con ese email, te hemos enviado un código a '}
        <strong className="break-all">{email}</strong>. Caduca en 10 minutos.
      </p>
      <Field
        label="Código de 6 dígitos"
        name="code"
        autoComplete="one-time-code"
        inputMode="numeric"
        pattern="[0-9]*"
        maxLength={6}
        required
        autoFocus
        value={code}
        onChange={(e) => setCode(e.target.value)}
        error={error}
        className="text-center text-2xl tracking-[0.5em]"
      />
      <Button type="submit" disabled={verify.isPending || code.trim().length === 0}>
        {verify.isPending ? 'Comprobando…' : 'Entrar'}
      </Button>
      <div className="flex flex-wrap gap-2">
        <Button variant="secondary" onClick={() => resend.mutate()} disabled={resend.isPending}>
          {resend.isPending ? 'Enviando…' : 'Reenviar código'}
        </Button>
        {onChangeEmail && (
          <Button variant="secondary" onClick={onChangeEmail}>
            Cambiar email
          </Button>
        )}
      </div>
    </form>
  )
}
