import { expect, test } from '@playwright/test'

test('navigates a responsive, offline preview without sending approval requests', async ({
  page,
  baseURL,
}, testInfo) => {
  const requests: string[] = []
  const errors: string[] = []
  page.on('request', (request) => requests.push(request.url()))
  page.on('pageerror', (error) => errors.push(error.message))
  await page.goto('/preview')
  await expect(page.getByText('Preview · API not connected')).toBeVisible()
  await page.getByRole('link', { name: 'Explore the run preview' }).click()
  await expect(
    page.getByRole('heading', { level: 1, name: 'Prevent duplicate event credit' }),
  ).toBeVisible()
  await expect(page.getByRole('button', { name: 'Approve plan' })).toBeDisabled()
  await page.getByRole('button', { name: 'Why are actions unavailable?' }).click()
  await expect(page.getByText(/Only the Go API can validate/)).toBeVisible()
  // Reload a deep link through Go's SPA fallback, not Vite's development server.
  await page.reload()
  await expect(
    page.getByRole('heading', { level: 1, name: 'Prevent duplicate event credit' }),
  ).toBeVisible()
  await expect(page.getByRole('button', { name: 'Authorize publication' })).toBeDisabled()
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(
    true,
  )
  expect(errors).toEqual([])
  expect(requests.filter((url) => new URL(url).origin !== new URL(baseURL!).origin)).toEqual([])
  expect(requests.filter((url) => new URL(url).pathname.startsWith('/v1/'))).toEqual([])
  await page.screenshot({ path: testInfo.outputPath('run-preview.png'), fullPage: true })
})

test('Go preserves missing API and asset responses', async ({ request }) => {
  for (const path of ['/v1/runs/unknown', '/assets/missing.js']) {
    const response = await request.get(path)
    expect(response.status()).toBe(404)
    expect(await response.text()).not.toContain('<!doctype html>')
  }
  expect((await request.post('/learn')).status()).toBe(405)
})

test('groups management under Workspace and preserves the legacy setup bookmark', async ({
  page,
  baseURL,
}) => {
  await page.goto('/onboarding')
  await expect(page).toHaveURL(new URL('/workspace', baseURL!).href)
  await expect(page.getByRole('heading', { level: 1, name: 'Workspace' })).toBeVisible()
  const menu = page.getByRole('button', { name: 'Menu', exact: true })
  if (await menu.isVisible()) await menu.click()
  await expect(
    page
      .getByRole('navigation', { name: 'Main navigation' })
      .getByRole('link', { name: 'Workspace', exact: true }),
  ).toHaveAttribute('aria-current', 'page')
  await expect(page.getByRole('link', { name: 'Workspace setup', exact: true })).toHaveCount(0)
  await expect(page.getByRole('link', { name: 'Sign in with GitHub', exact: true })).toBeVisible()
  await expect(page.getByText('Sample runs', { exact: true })).toHaveCount(0)
  await page.reload()
  await expect(page.getByRole('heading', { level: 1, name: 'Workspace' })).toBeVisible()
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true)
  await page.getByRole('link', { name: 'Explore the synthetic workspace preview' }).click()
  await expect(page).toHaveURL(new URL('/preview', baseURL!).href)
  await expect(
    page.getByRole('banner').getByText('Synthetic preview', { exact: true }),
  ).toBeVisible()
})
