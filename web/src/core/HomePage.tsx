import { useMutation } from '@tanstack/react-query'
import { Button } from '../ui/form'
import { logout, useSession } from './auth/session'

export function HomePage() {
  const user = useSession()
  const out = useMutation({ mutationFn: logout })
  return (
    <main className="mx-auto flex min-h-dvh max-w-md flex-col justify-center gap-3 px-4 py-8">
      <h1 className="text-4xl font-bold tracking-tight text-brand-600">Hola casa</h1>
      <p className="text-lg text-slate-600">Bienvenido a tu Hub Familiar. Pronto podrás crear tu casa e invitar a los tuyos.</p>
      {user && (
        <div className="mt-6 flex flex-col gap-3 rounded-2xl border border-slate-200 bg-white p-4">
          <p className="text-slate-700">
            Has entrado como <strong className="break-all">{user.name || user.email}</strong>
            {user.name && user.email ? <span className="block break-all text-sm text-slate-500">{user.email}</span> : null}
          </p>
          <Button variant="secondary" onClick={() => out.mutate()} disabled={out.isPending}>
            {out.isPending ? 'Cerrando sesión…' : 'Cerrar sesión'}
          </Button>
        </div>
      )}
    </main>
  )
}
