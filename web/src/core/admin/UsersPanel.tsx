import { useId } from 'react'
import { useMutation, useQuery } from '@tanstack/react-query'
import { Button } from '../../ui/Button'
import { ErrorState } from '../../ui/ErrorState'
import { Skeleton } from '../../ui/Skeleton'
import { expectedMessage, isUnexpected } from '../auth/errors'
import { adminUsersQuery, createAccessLink, formatDate, type AdminUser } from './api'
import { SecretLink } from './SecretLink'

const card = 'flex flex-col gap-3 rounded-2xl border border-slate-200 bg-white p-4'

/** Every account: only name, email, households and sign-up date. */
export function UsersPanel() {
  const q = useQuery(adminUsersQuery())
  return (
    <div className="flex flex-col gap-4">
      {q.isPending && <Skeleton label="Cargando usuarios…" />}
      {q.isError && <ErrorState message={expectedMessage(q.error, { hub: true })} onRetry={() => void q.refetch()} />}
      {q.data?.length === 0 && <p className="text-slate-600">Todavía no hay usuarios.</p>}
      {!!q.data?.length && (
        <ul aria-label="Usuarios" className="flex flex-col gap-3">
          {q.data.map((u) => <UserCard key={u.id} user={u} />)}
        </ul>
      )}
    </div>
  )
}

function UserCard({ user: u }: { user: AdminUser }) {
  const titleId = useId()
  const name = u.name || u.email
  return (
    <li aria-labelledby={titleId} className={card}>
      <div className="flex min-w-0 flex-col gap-0.5">
        <h3 id={titleId} className="break-words text-lg font-semibold">{name}</h3>
        <p className="break-all text-sm text-slate-600">{u.email}</p>
        <p className="text-sm text-slate-600">Alta: {formatDate(u.created)}</p>
      </div>
      {u.households.length === 0 ? (
        <p className="text-sm text-slate-600">No pertenece a ninguna casa.</p>
      ) : (
        <ul aria-label={`Casas de ${name}`} className="flex flex-wrap gap-1.5">
          {u.households.map((h) => (
            <li key={h.id} className="rounded-full bg-slate-100 px-2.5 py-0.5 text-sm">{`${h.name} (${h.role})`}</li>
          ))}
        </ul>
      )}
      <AccessLink userId={u.id} name={name} />
    </li>
  )
}

/**
 * Emergency access link: shown once, only while this component holds the
 * mutation result. gcTime 0 + reset() drop it from memory on dismiss/unmount.
 */
function AccessLink({ userId, name }: { userId: string; name: string }) {
  const create = useMutation({
    mutationFn: () => createAccessLink(userId),
    gcTime: 0,
    throwOnError: (e: Error) => isUnexpected(e, { hub: true }),
  })
  const error = create.error ? expectedMessage(create.error, { hub: true }) : null

  if (create.data) {
    return (
      <div className="flex flex-col gap-2 rounded-xl bg-amber-50 p-3 text-amber-950">
        <p className="text-sm">
          Envíalo solo a {name}, por un canal privado: da acceso a su cuenta sin código. Caduca el {formatDate(create.data.expiresAt, true)} y no
          se volverá a mostrar.
        </p>
        <SecretLink label={`Enlace de acceso de ${name}`} value={create.data.link} />
        <Button variant="secondary" onClick={() => create.reset()}>Ocultar enlace</Button>
      </div>
    )
  }
  return (
    <>
      {error && <p role="alert" className="text-sm font-medium text-red-700">{error}</p>}
      <Button variant="secondary" aria-label={`Crear enlace de acceso para ${name}`} disabled={create.isPending} onClick={() => create.mutate()}>
        {create.isPending ? 'Creando enlace…' : 'Crear enlace de acceso'}
      </Button>
    </>
  )
}
