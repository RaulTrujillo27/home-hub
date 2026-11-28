import { render } from '@testing-library/react'
import { QueryClientProvider } from '@tanstack/react-query'
import { createMemoryHistory, RouterProvider } from '@tanstack/react-router'
import { ClientResponseError } from 'pocketbase'
import { createAppRouter } from '../core/router'
import { queryClient } from '../lib/queryClient'
import { pb } from '../lib/pb'

/** A syntactically valid JWT that expires in an hour (signature is not checked client side). */
export function fakeToken(id = 'u1'): string {
  const enc = (o: object) => btoa(JSON.stringify(o)).replace(/=+$/, '').replace(/\+/g, '-').replace(/\//g, '_')
  return `${enc({ alg: 'HS256', typ: 'JWT' })}.${enc({ id, type: 'auth', exp: Math.floor(Date.now() / 1000) + 3600 })}.sig`
}

export function signIn(record: Record<string, unknown> = { id: 'u1', email: 'ana@example.com', name: 'Ana' }) {
  pb.authStore.save(fakeToken(String(record.id)), { collectionName: 'users', ...record } as never)
}

export function apiError(status: number, message: string, data: Record<string, unknown> = {}) {
  return new ClientResponseError({ status, response: { status, message, data } })
}

export function renderApp(path: string) {
  const router = createAppRouter(createMemoryHistory({ initialEntries: [path] }))
  render(
    <QueryClientProvider client={queryClient}>
      <RouterProvider router={router} />
    </QueryClientProvider>,
  )
  return router
}

export type ModuleItemFixture = { id: string; dependencies: string[]; enabled: boolean; settings: unknown }

export const moduleItem = (id: string, enabled: boolean, dependencies: string[] = []): ModuleItemFixture => ({ id, dependencies, enabled, settings: {} })

const MODULES_GET = /^\/api\/hub\/households\/([^/]+)\/modules$/

type SendOptions = { method?: string; body?: unknown }

function isModulesGet(path: unknown, options?: SendOptions) {
  return typeof path === 'string' && MODULES_GET.test(path) && (!options?.method || options.method === 'GET')
}

/**
 * pb.send mock for the shell: GET /api/hub/households/{id}/modules answers from
 * `modules` (by household id; an Error rejects; missing → no modules). Every
 * other call takes the next of `results` (an Error rejects, a function is
 * called with (path, options), anything else resolves); the last one repeats.
 */
export function mockHubSend(modules: Record<string, ModuleItemFixture[] | Error> = {}, ...results: unknown[]) {
  const spy = vi.isMockFunction(pb.send) ? vi.mocked(pb.send) : vi.spyOn(pb, 'send')
  let i = 0
  spy.mockImplementation((async (path: string, options?: SendOptions) => {
    if (isModulesGet(path, options)) {
      const items = modules[MODULES_GET.exec(path)![1]!] ?? []
      if (items instanceof Error) throw items
      return { items: structuredClone(items) }
    }
    const result = results[Math.min(i++, results.length - 1)]
    if (result instanceof Error) throw result
    if (typeof result === 'function') return result(path, options)
    return result
  }) as never)
  return spy
}

/** Calls to pb.send other than the shell's GET of the household modules. */
export function hubCalls(send: { mock: { calls: unknown[][] } }) {
  return send.mock.calls.filter(([path, options]) => !isModulesGet(path, options as SendOptions))
}

export function listResult<T>(items: T[], page = 1, totalPages = 1, perPage = 20) {
  return { page, perPage, totalItems: items.length, totalPages, items }
}

/** Activity feed mock: every page answers `items` (or rejects with an Error). */
export function mockActivity(items: unknown[] | Error = []) {
  return vi.spyOn(pb.collection('activity'), 'getList').mockImplementation((async () => {
    if (items instanceof Error) throw items
    return listResult(items)
  }) as never)
}
