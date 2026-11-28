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
