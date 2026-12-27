import { expect, test } from '@playwright/test'

test('inspects scoped token usage and mock resets without provider requests', async ({
  page,
  baseURL,
}, testInfo) => {
  const requests: string[] = []
  const errors: string[] = []
  page.on('request', (request) => requests.push(request.url()))
  page.on('pageerror', (error) => errors.push(error.message))
  await page.goto('/usage?user=an&project=credit')
  await expect(page.getByText('8,600', { exact: true })).toBeVisible()
  await expect(page.getByText('7,700 tokens', { exact: true })).toBeVisible()
  await expect(page.getByText('Provider quota unavailable.')).toBeVisible()
  await page.getByText('Budget reset history', { exact: true }).first().click()
  await expect(page.getByText(/2026-12-26 00:00 UTC — Scheduled/).first()).toBeVisible()
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true)
  await page.screenshot({ path: testInfo.outputPath('token-budgets.png'), fullPage: true })
  await page.getByLabel('Project scope').selectOption('billing')
  await expect(page.getByRole('heading', { name: 'Tokens & budgets' })).toBeVisible()
  await expect(page.getByText('9,000', { exact: true })).toBeVisible()
  await page.getByRole('link', { name: 'BL-202 · Resolve rounding discrepancy' }).click()
  await expect(page.getByRole('heading', { name: 'Task token usage' })).toBeVisible()
  await expect(page.getByText('4,400', { exact: true })).toBeVisible()
  await page.getByText('Usage by run and agent', { exact: true }).click()
  await expect(page.getByText(/mock-bl-202-0/).first()).toBeVisible()
  await page.reload()
  await expect(page.getByText('4,400', { exact: true })).toBeVisible()
  expect(errors).toEqual([])
  expect(
    requests.filter(
      (url) =>
        new URL(url).origin !== new URL(baseURL!).origin ||
        new URL(url).pathname.startsWith('/v1/'),
    ),
  ).toEqual([])
})
