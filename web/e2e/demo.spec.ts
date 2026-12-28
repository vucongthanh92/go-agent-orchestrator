import { expect, test } from '@playwright/test'

test('completes a mock workflow, resets and cancels without API calls', async ({
  page,
  baseURL,
}, testInfo) => {
  const requests: string[] = []
  const errors: string[] = []
  page.on('request', (request) => requests.push(request.url()))
  page.on('pageerror', (error) => errors.push(error.message))
  await page.goto('/preview')
  await page.getByRole('link', { name: 'Start interactive demo' }).click()
  await page.getByLabel('Task title').fill('Fix duplicate event credits')
  await page.getByRole('button', { name: 'Create demo task' }).click()
  await expect(page.getByRole('button', { name: 'Simulate plan approval' })).toBeDisabled()
  await page.getByRole('checkbox').check()
  await page.getByRole('button', { name: 'Simulate plan approval' }).click()
  await expect(page.getByRole('button', { name: 'Simulate test approval' })).toBeDisabled()
  await page.getByRole('button', { name: 'Inspect synthetic evidence' }).click()
  await expect(page.getByText('[E1, E1] → 100', { exact: false })).toBeVisible()
  await page.getByRole('checkbox').check()
  for (const name of [
    'Simulate test approval',
    'Simulate implementation',
    'Simulate verification',
    'Simulate review',
  ]) {
    await page.getByRole('button', { name, exact: true }).click()
  }
  await expect(page.getByRole('button', { name: 'Simulate draft publication' })).toBeDisabled()
  await page.getByRole('checkbox').check()
  await page.getByRole('button', { name: 'Simulate draft publication' }).click()
  await expect(page.getByRole('heading', { name: 'Draft PR · simulated' })).toBeVisible()
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true)
  await page.screenshot({ path: testInfo.outputPath('demo-complete.png'), fullPage: true })
  await page.reload()
  await expect(page.getByRole('button', { name: 'Create demo task' })).toBeVisible()
  await page.getByRole('button', { name: 'Create demo task' }).click()
  await page.getByRole('button', { name: 'Cancel demo run' }).click()
  await expect(page.getByRole('heading', { name: 'Demo cancelled' })).toBeVisible()
  await page.getByRole('button', { name: 'Reset demo' }).click()
  await expect(page.getByRole('button', { name: 'Create demo task' })).toBeVisible()
  expect(errors).toEqual([])
  expect(
    requests.filter(
      (url) =>
        new URL(url).origin !== new URL(baseURL!).origin ||
        new URL(url).pathname.startsWith('/v1/'),
    ),
  ).toEqual([])
})
