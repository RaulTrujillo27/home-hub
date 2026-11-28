import { expect, test } from '@playwright/test'

test('sin sesión, la home lleva al login', async ({ page }) => {
  await page.goto('/')
  await expect(page.getByRole('heading', { name: 'Entrar' })).toBeVisible()
})
