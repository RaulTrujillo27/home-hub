import { expect, type Page } from '@playwright/test'
import { nextMessage, otpFrom, seenIds } from './mailpit'

export const CODE_SUBJECT = /código de acceso/

/** Second login step: reads the emailed code from Mailpit and submits it. */
export async function enterCode(page: Page, email: string, seen: Set<string>) {
  const codeField = page.getByLabel('Código de 6 dígitos')
  await expect(codeField).toBeVisible()
  await codeField.fill(otpFrom(await nextMessage(page.request, email, CODE_SUBJECT, seen)))
  await page.getByRole('button', { name: 'Entrar', exact: true }).click()
}

/** Full login by emailed code from /login. */
export async function loginByCode(page: Page, email: string) {
  const seen = await seenIds(page.request, email)
  await page.goto('/login')
  await page.getByLabel('Tu email').fill(email)
  await page.getByRole('button', { name: 'Enviarme un código' }).click()
  await enterCode(page, email, seen)
  await expect(page).not.toHaveURL(/\/login/)
}
