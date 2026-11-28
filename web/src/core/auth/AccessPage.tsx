import { useState } from 'react'
import { useMutation } from '@tanstack/react-query'
import { Link, useNavigate } from '@tanstack/react-router'
import type { RecordModel } from 'pocketbase'
import { pb } from '../../lib/pb'
import { Button } from '../../ui/Button'
import { AuthLayout } from '../../ui/form'
import { expectedMessage, isUnexpected } from './errors'
import { forgetHashSecret, startSession, takeHashSecret } from './session'

/** Emergency single-use access link issued by the platform admin. */
async function redeem(token: string) {
  const res = await pb.send<{ token: string; record: RecordModel }>('/api/hub/access', { method: 'POST', body: { token } })
  forgetHashSecret()
  await startSession(res.token, res.record)
}

export function AccessPage() {
  const [token] = useState(takeHashSecret)
  const navigate = useNavigate()
  const access = useMutation({
    mutationFn: () => redeem(token),
    onSuccess: () => navigate({ to: '/', replace: true }),
    throwOnError: (e) => isUnexpected(e, { hub: true }),
  })
  const error = expectedMessage(access.error, { hub: true })

  return (
    <AuthLayout title="Acceso con enlace">
      {token ? (
        <>
          <p className="text-slate-700">Este enlace es de un solo uso y caduca en 24 horas.</p>
          {error && (
            <p role="alert" className="rounded-xl bg-red-50 p-3 text-sm font-medium text-red-700">
              {error}
            </p>
          )}
          <Button onClick={() => access.mutate()} disabled={access.isPending || access.isSuccess}>
            {access.isPending ? 'Entrando…' : 'Entrar en mi cuenta'}
          </Button>
        </>
      ) : (
        <p className="text-slate-700">Este enlace no está completo. Pide al admin un enlace nuevo y ábrelo tal cual.</p>
      )}
      <Link to="/login" className="inline-flex min-h-11 items-center font-semibold text-brand-600 underline">
        Entrar con mi email
      </Link>
    </AuthLayout>
  )
}
