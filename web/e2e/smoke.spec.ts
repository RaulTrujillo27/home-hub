import { expect, test } from '@playwright/test'

test('la home muestra Hola casa', async ({ page }) => {
  await page.goto('/')
  await expect(page.getByRole('heading', { name: 'Hola casa' })).toBeVisible()
})
