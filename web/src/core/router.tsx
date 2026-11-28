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
import { HomePage } from './HomePage'
import { AccessPage } from './auth/AccessPage'
import { JoinPage } from './auth/JoinPage'
import { LoginPage } from './auth/LoginPage'
import { AuthedLayout } from './auth/AuthedLayout'
import { safeRedirect } from './auth/session'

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

const indexRoute = createRoute({ getParentRoute: () => authedRoute, path: '/', component: HomePage })

const routeTree = rootRoute.addChildren([loginRoute, joinRoute, accessRoute, authedRoute.addChildren([indexRoute])])

export function createAppRouter(history?: RouterHistory) {
  return createRouter({ routeTree, history })
}

export const router = createAppRouter()

declare module '@tanstack/react-router' {
  interface Register {
    router: typeof router
  }
}
