import { expect, test, type Locator, type Page } from '@playwright/test'
import { nextMessage, otpFrom, seenIds } from './mailpit'

export const CODE_SUBJECT = /código de acceso/

const TOO_MANY = 'Demasiados intentos'
/** How long the server's per-IP code windows may take to reset (authWithOTP: 180 s). */
const LIMIT_WAIT = 200_000

/**
 * Clicks `button` until `done` shows up. While the page says "Demasiados
 * intentos" (the server's per-IP code limits are shared with the other spec
 * files of the run), it waits and clicks again, like `untilAllowed` does for
 * API logins; the test gets that extra time only when it has to wait.
 * Rejected requests do not spend the allowance.
 */
async function clickUntil(page: Page, button: Locator, done: Locator) {
  const tooMany = page.getByRole('alert').filter({ hasText: TOO_MANY })
  await button.click()
  await expect(done.or(tooMany).first()).toBeVisible()
  if (await done.isVisible()) return
  test.info().setTimeout(test.info().timeout + LIMIT_WAIT)
  await expect(async () => {
    if (await tooMany.isVisible()) await button.click({ timeout: 2_000 })
    await expect(done).toBeVisible({ timeout: 2_000 })
  }).toPass({ timeout: LIMIT_WAIT, intervals: [5_000] })
}

/** Second login step: reads the emailed code from Mailpit and submits it. */
export async function enterCode(page: Page, email: string, seen: Set<string>) {
  const codeField = page.getByLabel('Código de 6 dígitos')
  await expect(codeField).toBeVisible()
  await codeField.fill(otpFrom(await nextMessage(page.request, email, CODE_SUBJECT, seen)))
  // Signed in: the code step is gone.
  await clickUntil(page, page.getByRole('button', { name: 'Entrar', exact: true }), page.getByRole('main').filter({ hasNot: codeField }))
}

/** Full login by emailed code from /login. */
export async function loginByCode(page: Page, email: string) {
  const seen = await seenIds(page.request, email)
  await page.goto('/login')
  await page.getByLabel('Tu email').fill(email)
  await clickUntil(page, page.getByRole('button', { name: 'Enviarme un código' }), page.getByLabel('Código de 6 dígitos'))
  await enterCode(page, email, seen)
  await expect(page).not.toHaveURL(/\/login/)
}
