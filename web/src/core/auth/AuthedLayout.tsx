import { Navigate, Outlet } from '@tanstack/react-router'
import { useSession } from './session'

/** Everything under this layout requires a session. */
export function AuthedLayout() {
  const user = useSession()
  // Logout or a rejected token while on a private page.
  if (!user) return <Navigate to="/login" search={{}} replace />
  return <Outlet />
}
