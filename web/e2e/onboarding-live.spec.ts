import { expect, test } from '@playwright/test'

test('offline GitHub sign-in resumes organization, project, public repo and Inbox', async ({
  page,
  baseURL,
}, testInfo) => {
  test.skip(!process.env.GITHUB_UI_BASE_URL, 'requires the opt-in offline Go/PostgreSQL harness')
  const errors: string[] = []
  const unexpected: string[] = []
  page.on('pageerror', (error) => errors.push(error.message))
  // Only the consent navigation is intercepted. Every app request uses real Go/PostgreSQL.
  await page.route('https://github.com/**', async (route) => {
    const url = new URL(route.request().url())
    expect(url.pathname).toBe('/login/oauth/authorize')
    expect(url.searchParams.get('scope')).toBe('read:user')
    expect(url.searchParams.get('code_challenge_method')).toBe('S256')
    expect(url.searchParams.has('client_secret')).toBe(false)
    await route.fulfill({
      status: 302,
      headers: {
        location: `${baseURL}/v1/ui/auth/github/callback?state=${encodeURIComponent(url.searchParams.get('state')!)}&code=fixture-code`,
      },
    })
  })
  page.on('request', (request) => {
    const url = new URL(request.url())
    if (url.origin !== new URL(baseURL!).origin && url.origin !== 'https://github.com')
      unexpected.push(url.origin)
  })
  await page.goto('/login')
  await page.getByRole('button', { name: 'Sign in with GitHub', exact: true }).click()
  await expect(page.getByRole('heading', { name: 'Workspace Management' })).toBeVisible()
  await expect(page.getByRole('banner').getByText('fixture-owner', { exact: true })).toBeVisible()
  await expect(page).toHaveURL(new URL('/settings', baseURL!).href)
  const menu = page.getByRole('button', { name: 'Menu', exact: true })
  if (await menu.isVisible()) await menu.click()
  await expect(
    page
      .getByRole('navigation', { name: 'Main navigation' })
      .getByRole('link', { name: 'Settings', exact: true }),
  ).toHaveAttribute('aria-current', 'page')
  await expect(page.getByRole('link', { name: 'Workspace setup', exact: true })).toHaveCount(0)
  await page
    .getByLabel('Organization name', { exact: true })
    .fill(`Browser organization ${testInfo.project.name}`)
  await page.getByRole('button', { name: 'Create organization', exact: true }).click()
  await expect(page.getByRole('combobox', { name: 'Organization', exact: true })).not.toHaveValue(
    '',
  )
  await page
    .getByLabel('Project name', { exact: true })
    .fill(`Browser project ${testInfo.project.name}`)
  await page.getByRole('button', { name: 'Create project', exact: true }).click()
  await page.getByRole('tab', { name: 'Repository', exact: true }).click()
  await expect(page.getByRole('heading', { name: 'Connect a public repository' })).toBeVisible()
  await page.getByRole('combobox', { name: 'Public repository', exact: true }).selectOption('701')
  const link = page.getByRole('button', { name: 'Link repository', exact: true })
  await expect(link).toBeDisabled()
  await page.getByRole('checkbox', { name: /I confirm this repository/ }).check()
  await link.click()
  await expect(page.getByRole('heading', { name: 'Repository connected' })).toBeVisible()
  await page.getByRole('tab', { name: 'General', exact: true }).click()
  const renamedOrg = `Renamed organization ${testInfo.project.name}`
  const renamedProject = `Renamed project ${testInfo.project.name}`
  const latestProject = `Latest project ${testInfo.project.name}`
  await page.getByRole('button', { name: 'Edit organization', exact: true }).click()
  await expect(page.getByLabel('New organization name')).toHaveValue(
    `Browser organization ${testInfo.project.name}`,
  )
  await page.getByLabel('New organization name').fill('Discard this change')
  await page.getByRole('button', { name: 'Cancel', exact: true }).click()
  await page.getByRole('button', { name: 'Edit organization', exact: true }).click()
  await page.getByLabel('New organization name').fill(renamedOrg)
  await page.getByRole('button', { name: 'Save name', exact: true }).click()
  await expect(page.getByRole('button', { name: 'Edit organization', exact: true })).toBeVisible()
  await expect(
    page.getByRole('combobox', { name: 'Organization', exact: true }).locator('option:checked'),
  ).toHaveText(renamedOrg)
  await page.getByRole('button', { name: 'Edit project', exact: true }).click()
  await page.getByLabel('New project name').fill(renamedProject)
  await page.getByRole('button', { name: 'Save name', exact: true }).click()
  await expect(page.getByRole('button', { name: 'Edit project', exact: true })).toBeVisible()
  const stale = await page.context().newPage()
  stale.on('pageerror', (error) => errors.push(error.message))
  await stale.goto('/settings')
  await stale
    .getByRole('combobox', { name: 'Organization', exact: true })
    .selectOption({ label: renamedOrg })
  await stale
    .getByRole('combobox', { name: 'Project', exact: true })
    .selectOption({ label: renamedProject })
  await stale.getByRole('button', { name: 'Edit project', exact: true }).click()
  await stale.getByLabel('New project name').fill('Stale proposal')
  await page.getByRole('button', { name: 'Edit project', exact: true }).click()
  await page.getByLabel('New project name').fill(latestProject)
  await page.getByRole('button', { name: 'Save name', exact: true }).click()
  await expect(page.getByRole('button', { name: 'Edit project', exact: true })).toBeVisible()
  await stale.getByRole('button', { name: 'Save name', exact: true }).click()
  await expect(stale.getByRole('alert')).toContainText('This name or request changed elsewhere')
  await expect(stale.getByRole('button', { name: 'Retry same save', exact: true })).toBeDisabled()
  await stale.getByRole('button', { name: 'Refresh current names', exact: true }).click()
  await expect(
    stale.getByRole('combobox', { name: 'Project', exact: true }).locator('option:checked'),
  ).toHaveText(latestProject)
  await stale.close()
  await page.getByRole('tab', { name: 'Repository', exact: true }).click()
  await page.getByRole('button', { name: 'Open project Inbox', exact: true }).click()
  await expect(page.getByText('Local Inbox loaded', { exact: true })).toBeVisible()
  await expect(page.getByText('https://github.com/fixture/public', { exact: true })).toBeVisible()
  await page.reload()
  await expect(page.getByText('Local Inbox loaded', { exact: true })).toBeVisible()
  expect(await page.evaluate(() => document.cookie.includes('gao_owner'))).toBe(false)
  expect(await page.evaluate(() => localStorage.length + sessionStorage.length)).toBe(0)
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true)
  await page.getByRole('link', { name: 'Switch project', exact: true }).click()
  await expect(page.getByRole('heading', { name: 'Workspace Management' })).toBeVisible()
  await page
    .getByRole('combobox', { name: 'Organization', exact: true })
    .selectOption({ label: renamedOrg })
  await page
    .getByRole('combobox', { name: 'Project', exact: true })
    .selectOption({ label: latestProject })
  await page.getByRole('tab', { name: 'Repository', exact: true }).click()
  await expect(page.getByRole('heading', { name: 'Repository connected' })).toBeVisible()
  await page.getByRole('tab', { name: 'General', exact: true }).click()
  await page.getByRole('button', { name: 'Archive organization', exact: true }).click()
  await expect(page.getByText('Archive child projects first: 1', { exact: true })).toBeVisible()
  await expect(page.getByRole('button', { name: 'Confirm archive', exact: true })).toBeDisabled()
  await page.getByRole('button', { name: 'Cancel', exact: true }).click()
  await page.getByRole('button', { name: 'Archive project', exact: true }).click()
  await page.getByLabel('Type the name to archive').fill('wrong name')
  await expect(page.getByRole('button', { name: 'Confirm archive', exact: true })).toBeDisabled()
  await page.getByLabel('Type the name to archive').fill(latestProject)
  await page.getByRole('button', { name: 'Confirm archive', exact: true }).click()
  await expect(page.getByRole('checkbox', { name: 'Show archived workspaces' })).toBeEnabled()
  await page.getByRole('checkbox', { name: 'Show archived workspaces' }).check()
  await page
    .getByRole('combobox', { name: 'Organization', exact: true })
    .selectOption({ label: renamedOrg })
  await page
    .getByRole('combobox', { name: 'Project', exact: true })
    .selectOption({ label: latestProject })
  await expect(page.getByText('Project archived', { exact: true })).toBeVisible()
  await expect(page.getByRole('button', { name: 'Edit project', exact: true })).toBeDisabled()
  await page.getByRole('tab', { name: 'History', exact: true }).click()
  await page.getByRole('button', { name: 'Load history', exact: true }).click()
  await expect(page.getByText('No tasks recorded for this project.', { exact: true })).toBeVisible()
  await page.getByRole('tab', { name: 'General', exact: true }).click()
  await page.getByRole('button', { name: 'Archive organization', exact: true }).click()
  await page.getByLabel('Type the name to archive').fill(renamedOrg)
  await page.getByRole('button', { name: 'Confirm archive', exact: true }).click()
  await expect(
    page.getByRole('button', { name: 'Restore organization', exact: true }),
  ).toBeVisible()
  await page.getByRole('button', { name: 'Restore project', exact: true }).click()
  await expect(page.getByText('Restore the organization first: 1', { exact: true })).toBeVisible()
  await expect(page.getByRole('button', { name: 'Confirm restore', exact: true })).toBeDisabled()
  await page.getByRole('button', { name: 'Cancel', exact: true }).click()
  await page.getByRole('button', { name: 'Restore organization', exact: true }).click()
  await page.getByLabel('Type the name to restore').fill(renamedOrg)
  await page.getByRole('button', { name: 'Confirm restore', exact: true }).click()
  await expect(page.getByText('Organization active', { exact: true })).toBeVisible()
  await expect(page.getByText('Project archived', { exact: true })).toBeVisible()
  await page.getByRole('button', { name: 'Restore project', exact: true }).click()
  await page.getByLabel('Type the name to restore').fill(latestProject)
  await page.getByRole('button', { name: 'Confirm restore', exact: true }).click()
  await expect(page.getByText('Project active', { exact: true })).toBeVisible()
  await page.getByRole('tab', { name: 'Repository', exact: true }).click()
  await expect(page.getByRole('button', { name: 'Open project Inbox', exact: true })).toBeEnabled()
  await page.reload()
  await page
    .getByRole('combobox', { name: 'Organization', exact: true })
    .selectOption({ label: renamedOrg })
  await page
    .getByRole('combobox', { name: 'Project', exact: true })
    .selectOption({ label: latestProject })
  await page.getByLabel('Publish app installation ID').fill('93')
  await expect(page.getByRole('button', { name: 'Verify and save grant' })).toBeDisabled()
  await page.getByRole('checkbox', { name: 'Confirm this grant for the linked repository' }).check()
  await page.getByRole('button', { name: 'Verify and save grant' }).click()
  await expect(page.getByText('A grant is saved for this project.')).toBeVisible()
  await page.getByRole('tab', { name: 'Integrations', exact: true }).click()
  await page.getByRole('button', { name: 'Connect GitHub Issues' }).click()
  await expect(page.getByRole('button', { name: 'Recheck GitHub Issues' })).toBeVisible()
  await page.getByLabel('Jira Cloud ID').fill('55555555-5555-4555-8555-555555555555')
  await page.getByLabel('Jira project ID').fill('10001')
  await page.getByRole('button', { name: 'Connect Jira Cloud' }).click()
  await expect(page.getByRole('button', { name: 'Recheck Jira Cloud' })).toBeVisible()
  await page.getByRole('button', { name: 'Sync GitHub Issues now' }).click()
  await expect(page.getByText('Sync queued', { exact: true })).toBeVisible()
  await page.getByRole('checkbox', { name: 'Sync Jira Cloud periodically' }).click()
  await expect(page.getByRole('checkbox', { name: 'Sync Jira Cloud periodically' })).toBeChecked()
  await page.getByRole('tab', { name: 'Execution profile', exact: true }).click()
  await expect(page.getByText(/Tasks stay in handoff mode until you save a profile/)).toBeVisible()
  await page.getByLabel('Allowed paths, one per line').fill('.github')
  await page.getByRole('checkbox', { name: /^Approve this profile/ }).check()
  await page.getByRole('button', { name: 'Save execution profile' }).click()
  await expect(page.getByRole('alert')).toContainText('is always protected')
  await page.getByLabel('Allowed paths, one per line').fill('internal')
  await page.getByRole('checkbox', { name: /^Approve this profile/ }).check()
  await page.getByRole('button', { name: 'Save execution profile' }).click()
  await expect(page.getByText('Saved as policy revision 2 for branch main.')).toBeVisible()
  // Archiving cleared the active project, so choose it again. The select stays disabled
  // until the server confirms the switch.
  const scope = page.getByLabel('Active project')
  await scope.selectOption({ label: latestProject })
  await expect(page.getByText('Switching project…')).toHaveCount(0)
  await expect(scope).toBeEnabled()
  await expect(scope.locator('option:checked')).toHaveText(latestProject)
  await page.goto('/tasks')
  await page.getByRole('button', { name: 'New task', exact: true }).click()
  await page.getByLabel('Task title', { exact: true }).fill('Verify workspace intake')
  await page.getByLabel('Task description', { exact: true }).fill('Create a handoff task.')
  await page.getByLabel('Commit SHA', { exact: true }).fill('a'.repeat(40))
  await page.getByRole('button', { name: 'Create task', exact: true }).click()
  await expect(
    page.getByRole('status').filter({ hasText: /Task .* created with run/ }),
  ).toBeVisible()
  await expect(page.getByRole('row').filter({ hasText: 'Waiting for a worker' })).toBeVisible()
  await page.goto('/runs')
  await page.getByRole('row').getByRole('link').first().click()
  await expect(page.getByRole('heading', { name: 'Workspace pipeline' })).toBeVisible()
  await expect(page.getByRole('button', { name: 'Approve plan', exact: true })).toBeDisabled()
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true)
  await page.screenshot({ path: testInfo.outputPath('live-run.png'), fullPage: true })
  await page.goto('/settings?section=history')
  await page
    .getByRole('combobox', { name: 'Organization', exact: true })
    .selectOption({ label: renamedOrg })
  await page
    .getByRole('combobox', { name: 'Project', exact: true })
    .selectOption({ label: latestProject })
  await page.getByRole('button', { name: 'Load history', exact: true }).click()
  await expect(page.getByText(/^Run [0-9a-f-]{36} · QUEUED · repository$/)).toBeVisible()
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true)
  await page.screenshot({ path: testInfo.outputPath('offline-onboarding.png'), fullPage: true })
  await page.getByRole('button', { name: 'Sign out', exact: true }).click()
  await expect(page.getByRole('button', { name: 'Sign in with GitHub', exact: true })).toBeVisible()
  await page.goto('/onboarding')
  await expect(page).toHaveURL(new URL('/settings', baseURL!).href)
  await expect(page.getByRole('link', { name: 'Sign in with GitHub', exact: true })).toBeVisible()
  expect(errors).toEqual([])
  expect(unexpected).toEqual([])
})
