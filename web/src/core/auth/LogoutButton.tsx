import { useMutation } from '@tanstack/react-query'
import type { ComponentProps } from 'react'
import { Button } from '../../ui/Button'
import { logout } from './session'

type Props = Omit<ComponentProps<typeof Button>, 'onClick' | 'children'>

export function LogoutButton({ className = '', variant = 'secondary', disabled, ...props }: Props) {
  const out = useMutation({ mutationFn: logout })
  return (
    <Button {...props} variant={variant} className={className} onClick={() => out.mutate()} disabled={disabled || out.isPending}>
      {out.isPending ? 'Cerrando sesión…' : 'Cerrar sesión'}
    </Button>
  )
}
