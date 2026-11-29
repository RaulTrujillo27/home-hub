import { useMutation } from '@tanstack/react-query'
import { useState, type ComponentProps } from 'react'
import { modules } from '../../modules/index'
import { Button } from '../../ui/Button'
import { Sheet } from '../../ui/Sheet'
import { logout, useSession } from './session'

type Props = Omit<ComponentProps<typeof Button>, 'onClick' | 'children'>

/** Unsent changes of the user in the offline modules (D10 in #6). */
async function countPending(userId: string): Promise<number> {
  const counts = await Promise.all(modules.map((m) => m.pendingChanges?.(userId) ?? 0))
  return counts.reduce((a, b) => a + b, 0)
}

/**
 * "Cerrar sesión". With unsent offline changes it asks first (Cancelar /
 * Cerrar igualmente): logging out deletes every local copy of the user.
 */
export function LogoutButton({ className = '', variant = 'secondary', disabled, ...props }: Props) {
  const userId = useSession()?.id ?? ''
  // > 0: unsent changes; -1: they could not be counted (ask anyway).
  const [pending, setPending] = useState(0)
  const out = useMutation({ mutationFn: logout })
  const check = useMutation({
    mutationFn: () => countPending(userId),
    onSuccess: (n) => (n > 0 ? setPending(n) : out.mutate()),
    // Local storage failing must never prevent logging out: warn instead.
    onError: () => setPending(-1),
  })
  const busy = out.isPending || check.isPending
  return (
    <>
      <Button {...props} variant={variant} className={className} onClick={() => check.mutate()} disabled={disabled || busy}>
        {out.isPending ? 'Cerrando sesión…' : 'Cerrar sesión'}
      </Button>
      {pending !== 0 && (
        // Keys stay inside the dialog (a surrounding menu would close on Tab).
        <div onKeyDown={(e) => e.stopPropagation()}>
          <Sheet open onClose={() => setPending(0)} title="¿Cerrar sesión?">
            <p>
              {pending < 0
                ? 'No se ha podido comprobar si tienes cambios sin enviar; si cierras sesión, podrían perderse.'
                : `${pending === 1 ? 'Tienes 1 cambio sin enviar' : `Tienes ${pending} cambios sin enviar`}; si cierras sesión se perderán.`}{' '}
              Al cerrar sesión se borran de este dispositivo las listas guardadas.
            </p>
            <div className="flex gap-2">
              <Button variant="danger" className="flex-1" disabled={out.isPending} onClick={() => out.mutate()}>
                {out.isPending ? 'Cerrando sesión…' : 'Cerrar igualmente'}
              </Button>
              <Button variant="secondary" autoFocus onClick={() => setPending(0)}>Cancelar</Button>
            </div>
          </Sheet>
        </div>
      )}
    </>
  )
}
