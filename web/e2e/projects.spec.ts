import { expect, test } from '@playwright/test'

test('keeps multi-project assignments and detail context distinct', async ({
  page,
  baseURL,
}, testInfo) => {
  const requests: string[] = []
  const errors: string[] = []
  page.on('request', (request) => requests.push(request.url()))
  page.on('pageerror', (error) => errors.push(error.message))
  await page.goto('/my-tasks?user=an&project=all')
  await expect(page.getByRole('link', { name: 'Clarify invoice totals' })).toBeVisible()
  await expect(page.getByRole('link', { name: 'Validate negative credit amounts' })).toHaveCount(0)
  await expect(page.getByLabel('Demo member')).toHaveCount(0)
  await expect(page.getByText('Preview owner: An Nguyen')).toBeVisible()
  await page.goto('/my-tasks?user=binh&project=all')
  await expect(page.getByRole('link', { name: 'Clarify invoice totals' })).toBeVisible()
  await expect(page.getByRole('link', { name: 'Explain local setup' })).toHaveCount(0)
  await page.getByLabel('Project scope').selectOption('credit')
  await page.getByLabel('Assignee', { exact: true }).selectOption('an')
  await page.getByRole('link', { name: 'Prevent duplicate event credits' }).click()
  await expect(page.getByRole('heading', { name: 'Responsibility' })).toBeVisible()
  await expect(page.getByRole('complementary').getByText('Lead', { exact: true })).toBeVisible()
  await page.reload()
  await expect(page.getByRole('heading', { name: 'Prevent duplicate event credits' })).toBeVisible()
  await expect(page.getByRole('button', { name: 'Real approval unavailable' })).toBeDisabled()
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true)
  await page.screenshot({ path: testInfo.outputPath('task-detail.png'), fullPage: true })
  await page.getByRole('link', { name: '← Credit Engine tasks' }).click()
  await page.getByLabel('Search tasks').fill('nonexistent')
  await expect(page.getByRole('heading', { name: 'No matching tasks' })).toBeVisible()
  await page.getByRole('button', { name: 'Clear filters' }).click()
  await expect(page.getByRole('link', { name: 'Document event replay policy' })).toBeVisible()
  await page.goto('/projects/docs/tasks/DC-301?user=an')
  await expect(page.getByRole('heading', { name: 'Task unavailable' })).toBeVisible()
  expect(errors).toEqual([])
  expect(
    requests.filter(
      (url) =>
        new URL(url).origin !== new URL(baseURL!).origin ||
        new URL(url).pathname.startsWith('/v1/'),
    ),
  ).toEqual([])
})
