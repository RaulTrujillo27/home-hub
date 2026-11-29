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
import { modules } from '../modules/index'
import { RESERVED_MODULE_IDS } from '../modules/contract'
import { DashboardPage } from './shell/DashboardPage'
import { ModuleGate } from './shell/ModuleGate'
import { OfflineBanner } from './pwa/OfflineBanner'
import { UpdateNotice } from './pwa/UpdateNotice'

// Connection and update notices stay outside the boundary: still visible if a page fails.
const rootRoute = createRootRoute({
  component: () => (
    <>
      <OfflineBanner />
      <ErrorBoundary>
        <Outlet />
      </ErrorBoundary>
      <UpdateNotice />
    </>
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
// Household landing: the panel (widgets + activity). "La casa" (data, members, modules) lives in /casa.
const dashboardRoute = createRoute({ getParentRoute: () => householdRoute, path: '/', component: DashboardPage })
const settingsRoute = createRoute({ getParentRoute: () => householdRoute, path: '/casa', component: HouseholdPage })
const profileRoute = createRoute({ getParentRoute: () => householdRoute, path: '/profile', component: ProfilePage })

/**
 * Each registered module mounts under /h/$householdId/<id> behind ModuleGate
 * (rendered only when active in that household). Typed as the generic
 * "$moduleId" segment so links to any module page type-check.
 */
const moduleRoutes = modules.map((m) => {
  if (RESERVED_MODULE_IDS.includes(m.id)) throw new Error(`El id de módulo «${m.id}» está reservado`)
  const layout = createRoute({
    getParentRoute: () => householdRoute,
    path: m.id as '$moduleId',
    component: function ModuleLayout() {
      return <ModuleGate moduleId={m.id} />
    },
  })
  return layout.addChildren(m.routes(layout) as [])
})

const routeTree = rootRoute.addChildren([
  loginRoute,
  joinRoute,
  accessRoute,
  authedRoute.addChildren([indexRoute, adminRoute, householdRoute.addChildren([dashboardRoute, settingsRoute, profileRoute, ...moduleRoutes])]),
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

declare module '@tanstack/history' {
  interface HistoryState {
    /** Shown once by the selector after leaving a household the user cannot see. */
    notice?: 'no-access'
  }
}
