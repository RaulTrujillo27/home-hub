import { useMutation } from '@tanstack/react-query'
import { Button } from '../../ui/Button'
import { logout } from './session'

export function LogoutButton({ className = '' }: { className?: string }) {
  const out = useMutation({ mutationFn: logout })
  return (
    <Button variant="secondary" className={className} onClick={() => out.mutate()} disabled={out.isPending}>
      {out.isPending ? 'Cerrando sesión…' : 'Cerrar sesión'}
    </Button>
  )
}
