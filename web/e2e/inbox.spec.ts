import { expect, test } from '@playwright/test'

test('does not invent a connected source in the unconfigured preview', async ({ page }) => {
  await page.goto('/inbox')
  await expect(page.getByRole('heading', { level: 1, name: 'Inbox' })).toBeVisible()
  await expect(page.getByText('Local Inbox API unavailable.', { exact: true })).toBeVisible()
  await expect(page.getByRole('button', { name: 'Pair browser', exact: true })).toBeDisabled()
  await expect(page.getByLabel('Demo member')).toHaveCount(0)
  await expect(page.getByRole('button', { name: 'Create queued task', exact: true })).toHaveCount(0)
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true)
})
