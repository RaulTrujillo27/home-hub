import { expect, type APIRequestContext, type APIResponse } from '@playwright/test'
import { CODE_SUBJECT } from './auth'
import { WEB_URL } from './env'
import { nextMessage, otpFrom, seenIds } from './mailpit'

// Seeding through the server's public API (the same calls the web makes), never
// touching the database. Codes and tokens stay in memory: never logged.

export type Session = { token: string; record: { id: string; email: string } }
export type State = { cookies: []; origins: { origin: string; localStorage: { name: string; value: string }[] }[] }

/**
 * Sends a request and, while the server answers 429 (its per-IP code limits
 * are shared with the other spec files of the run), waits for the window to
 * reset and sends it again. Rejected requests do not spend the allowance.
 */
export async function untilAllowed(send: () => Promise<APIResponse>): Promise<APIResponse> {
  let res: APIResponse | undefined
  await expect
    .poll(async () => (res = await send()).status(), { message: 'el servidor sigue limitando las peticiones', timeout: 200_000, intervals: [5_000] })
    .not.toBe(429)
  return res!
}

async function json<T>(res: APIResponse, what: string): Promise<T> {
  expect(res.ok(), `${what}: HTTP ${res.status()}`).toBe(true)
  return (await res.json()) as T
}

/** Login by emailed code (request-otp + auth-with-otp), reading the code from Mailpit. */
export async function apiLogin(api: APIRequestContext, email: string): Promise<Session> {
  const seen = await seenIds(api, email)
  const { otpId } = await json<{ otpId: string }>(
    await untilAllowed(() => api.post('/api/collections/users/request-otp', { data: { email } })),
    'pedir código',
  )
  const password = otpFrom(await nextMessage(api, email, CODE_SUBJECT, seen))
  return json<Session>(
    await untilAllowed(() => api.post('/api/collections/users/auth-with-otp', { data: { otpId, password } })),
    'entrar con código',
  )
}

/** Browser storage of a logged-in session (what the SDK keeps in localStorage). */
export function stateOf(session: Session): State {
  return {
    cookies: [],
    origins: [{ origin: WEB_URL, localStorage: [{ name: 'pocketbase_auth', value: JSON.stringify(session) }] }],
  }
}

/** Authenticated calls to the hub API as `session`. */
export function asSession(api: APIRequestContext, session: Session) {
  const headers = { Authorization: session.token }
  return {
    async createHousehold(name: string): Promise<string> {
      const body = { name, icon: '🏠', timezone: 'Europe/Madrid', currency: 'EUR' }
      return (await json<{ id: string }>(await untilAllowed(() => api.post('/api/hub/households', { headers, data: body })), 'crear casa')).id
    },
    async addMember(household: string, email: string, name: string) {
      const path = `/api/hub/households/${household}/members`
      await json(await untilAllowed(() => api.post(path, { headers, data: { email, name } })), 'añadir miembro')
    },
    async enableModule(household: string, moduleId: string) {
      const path = `/api/hub/households/${household}/modules/${moduleId}`
      await json(await untilAllowed(() => api.put(path, { headers, data: { enabled: true } })), 'activar módulo')
    },
    async disableModule(household: string, moduleId: string) {
      const path = `/api/hub/households/${household}/modules/${moduleId}`
      await json(await untilAllowed(() => api.put(path, { headers, data: { enabled: false } })), 'desactivar módulo')
    },
    /** Raw GET: the caller checks the status (isolation tests expect refusals). */
    get(path: string, params?: Record<string, string>) {
      return api.get(path, { headers, params })
    },
    post(path: string, data: unknown) {
      return api.post(path, { headers, data })
    },
  }
}
