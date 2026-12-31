import { readFileSync } from 'node:fs'
import { expect, test } from '@playwright/test'

test('pairs and creates a task from a signed PostgreSQL Inbox entry', async ({
  page,
  baseURL,
}, testInfo) => {
  test.skip(!process.env.UI_INBOX_BROWSER_SETUP, 'requires the opt-in PostgreSQL browser harness')
  const codes = JSON.parse(readFileSync(process.env.UI_INBOX_BROWSER_SETUP!, 'utf8')) as Record<
    string,
    string
  >
  const title =
    testInfo.project.name === 'desktop' ? 'Desktop forwarding request' : 'Mobile forwarding request'
  const requests: string[] = []
  const errors: string[] = []
  page.on('request', (request) => requests.push(request.url()))
  page.on('pageerror', (error) => errors.push(error.message))
  await page.goto('/inbox')
  const code = page.getByLabel('One-time pairing code')
  await expect(code).toBeEnabled()
  await code.fill(codes[testInfo.project.name])
  await page.getByRole('button', { name: 'Pair browser', exact: true }).click()
  await expect(page.getByText('Local Inbox loaded', { exact: true })).toBeVisible()
  await expect(page.getByRole('article').getByText('GitHub Issues', { exact: true })).toBeVisible()
  await page.getByRole('button', { name: new RegExp(title) }).click()
  await page.getByLabel('Immutable base SHA').fill('b'.repeat(40))
  const create = page.getByRole('button', { name: 'Create queued task', exact: true })
  await expect(create).toBeDisabled()
  await page.getByRole('checkbox', { name: /^I reviewed this ticket/ }).check()
  await expect(create).toBeEnabled()
  await create.click()
  await expect(page.getByText('Task already created · QUEUED', { exact: true })).toBeVisible()
  await page.reload()
  await page.getByRole('button', { name: new RegExp(title) }).click()
  await expect(page.getByText('Task already created · QUEUED', { exact: true })).toBeVisible()
  expect(await page.evaluate(() => document.cookie.includes('gao_local_inbox'))).toBe(false)
  expect(await page.evaluate(() => localStorage.length + sessionStorage.length)).toBe(0)
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true)
  await page.screenshot({ path: testInfo.outputPath('live-inbox.png'), fullPage: true })
  await page.getByRole('button', { name: 'Disconnect', exact: true }).click()
  await expect(page.getByRole('button', { name: 'Pair browser', exact: true })).toBeVisible()
  expect(errors).toEqual([])
  expect(requests.filter((url) => new URL(url).origin !== new URL(baseURL!).origin)).toEqual([])
})
