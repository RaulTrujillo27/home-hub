import { createRootRoute, createRoute, createRouter, Outlet } from '@tanstack/react-router'
import { ErrorBoundary } from '../ui/ErrorBoundary'
import { HomePage } from './HomePage'

const rootRoute = createRootRoute({
  component: () => (
    <ErrorBoundary>
      <Outlet />
    </ErrorBoundary>
  ),
})

const indexRoute = createRoute({ getParentRoute: () => rootRoute, path: '/', component: HomePage })

const routeTree = rootRoute.addChildren([indexRoute])

export const router = createRouter({ routeTree })

declare module '@tanstack/react-router' {
  interface Register {
    router: typeof router
  }
}
