import { Navigate, Outlet } from '@tanstack/react-router'
import { usePushResync } from '../push/hooks'
import { useSession } from './session'

/** Everything under this layout requires a session. */
export function AuthedLayout() {
  const user = useSession()
  // On app open (and after logging in): hand this device's push subscription to the server again.
  usePushResync(user?.id)
  // Logout or a rejected token while on a private page.
  if (!user) return <Navigate to="/login" search={{}} replace />
  return <Outlet />
}
