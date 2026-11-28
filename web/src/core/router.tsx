import {
  createRootRoute,
  createRoute,
  createRouter,
  Outlet,
  redirect,
  type RouterHistory,
} from '@tanstack/react-router'
import { pb } from '../lib/pb'
import { ErrorBoundary } from '../ui/ErrorBoundary'
import { AdminPage } from './admin/AdminPage'
import { AccessPage } from './auth/AccessPage'
import { JoinPage } from './auth/JoinPage'
import { LoginPage } from './auth/LoginPage'
import { AuthedLayout } from './auth/AuthedLayout'
import { safeRedirect } from './auth/session'
import { HouseholdLayout } from './households/HouseholdLayout'
import { HouseholdPage } from './households/HouseholdPage'
import { ProfilePage } from './households/ProfilePage'
import { SelectorPage } from './households/SelectorPage'

const rootRoute = createRootRoute({
  component: () => (
    <ErrorBoundary>
      <Outlet />
    </ErrorBoundary>
  ),
})

const loginRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/login',
  validateSearch: (search: Record<string, unknown>): { redirect?: string } =>
    typeof search.redirect === 'string' ? { redirect: search.redirect } : {},
  beforeLoad: ({ search }) => {
    if (pb.authStore.isValid) throw redirect({ href: safeRedirect(search.redirect), replace: true })
  },
  component: LoginPage,
})

// Secrets travel in the fragment (/join#<code>, /access#<token>), never in the path.
const joinRoute = createRoute({ getParentRoute: () => rootRoute, path: '/join', component: JoinPage })
const accessRoute = createRoute({ getParentRoute: () => rootRoute, path: '/access', component: AccessPage })

const authedRoute = createRoute({
  getParentRoute: () => rootRoute,
  id: 'authed',
  beforeLoad: ({ location }) => {
    if (!pb.authStore.isValid) throw redirect({ to: '/login', search: { redirect: location.href }, replace: true })
  },
  component: AuthedLayout,
})

// "/" enters the last household; "/?switch=true" always shows the selector.
const indexRoute = createRoute({
  getParentRoute: () => authedRoute,
  path: '/',
  validateSearch: (search: Record<string, unknown>): { switch?: true } => (search.switch === true ? { switch: true } : {}),
  component: SelectorPage,
})

// Platform admin only; the server enforces it, the UI just keeps others out.
const adminRoute = createRoute({
  getParentRoute: () => authedRoute,
  path: '/admin',
  beforeLoad: () => {
    if (pb.authStore.record?.platform_role !== 'admin') throw redirect({ to: '/', replace: true })
  },
  component: AdminPage,
})

const householdRoute = createRoute({ getParentRoute: () => authedRoute, path: '/h/$householdId', component: HouseholdLayout })
const householdIndexRoute = createRoute({ getParentRoute: () => householdRoute, path: '/', component: HouseholdPage })
const profileRoute = createRoute({ getParentRoute: () => householdRoute, path: '/profile', component: ProfilePage })

const routeTree = rootRoute.addChildren([
  loginRoute,
  joinRoute,
  accessRoute,
  authedRoute.addChildren([indexRoute, adminRoute, householdRoute.addChildren([householdIndexRoute, profileRoute])]),
])

export function createAppRouter(history?: RouterHistory) {
  return createRouter({ routeTree, history })
}

export const router = createAppRouter()

declare module '@tanstack/react-router' {
  interface Register {
    router: typeof router
  }
}
