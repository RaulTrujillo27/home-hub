import { expect, type APIRequestContext } from '@playwright/test'
import { MAILPIT_URL } from './env'

type Summary = { ID: string; Subject: string }

async function search(request: APIRequestContext, to: string): Promise<Summary[]> {
  const res = await request.get(`${MAILPIT_URL}/api/v1/search`, { params: { query: `to:"${to}"`, limit: '50' } })
  expect(res.ok()).toBe(true)
  return ((await res.json()) as { messages: Summary[] }).messages
}

/** IDs of the messages already delivered to `to`, to tell the next one apart. */
export async function seenIds(request: APIRequestContext, to: string): Promise<Set<string>> {
  return new Set((await search(request, to)).map((m) => m.ID))
}

/** Waits for a new message to `to` whose subject matches, and returns its text body. */
export async function nextMessage(request: APIRequestContext, to: string, subject: RegExp, seen: Set<string>): Promise<string> {
  let id = ''
  await expect
    .poll(async () => {
      id = (await search(request, to)).find((m) => !seen.has(m.ID) && subject.test(m.Subject))?.ID ?? ''
      return id
    }, { message: `correo «${subject}» sin llegar`, timeout: 15_000 })
    .not.toBe('')
  const res = await request.get(`${MAILPIT_URL}/api/v1/message/${id}`)
  expect(res.ok()).toBe(true)
  const msg = (await res.json()) as { Text: string; HTML: string }
  return msg.Text || msg.HTML
}

/** The 6-digit login code from a body (never logged). */
export function otpFrom(body: string): string {
  const code = /\b(\d{6})\b/.exec(body)?.[1]
  expect(code, 'código de 6 dígitos en el correo').toBeTruthy()
  return code!
}
