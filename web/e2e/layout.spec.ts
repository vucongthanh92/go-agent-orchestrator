import { expect, test, type Page } from '@playwright/test'

// The preview server has no API, so these replies are fixtures. They check layout only.
const project = '00000000-0000-4000-8000-0000000000a1'
const replies: Record<string, unknown> = {
  'auth/github': {
    configured: true,
    setup_required: false,
    session: { display_name: 'fixture-owner', csrf_token: 'x', active_project_id: project },
  },
  onboarding: {
    organizations: [{ id: 'org-1', name: 'Fixture studio', name_version: 0, archived_at: null }],
    projects: [
      {
        id: project,
        org_id: 'org-1',
        name: 'A project with quite a long descriptive name',
        repository: 'https://github.com/fixture/a-repository-with-a-long-name',
        repository_id: 701,
        enabled: true,
        archived_at: null,
      },
    ],
  },
  session: { project_id: project, display_name: 'fixture-owner', repository: '', csrf_token: 'x' },
  sources: { sources: [] },
  inbox: {
    items: [
      {
        id: 'item-1',
        source_id: 'source-1',
        revision: 'a'.repeat(64),
        needs_sync: false,
        updated_at: '2026-12-28T00:00:00Z',
        snapshot: {
          title: 'A ticket with a title that is long enough to wrap on a phone',
          body: 'Body',
          key: '#42',
          state: 'open',
          url: 'https://github.com/fixture/repo/issues/42',
        },
      },
    ],
    next_cursor: '',
  },
  [`workspace/projects/${project}/history`]: {
    tasks: [
      {
        id: 'task-1',
        created_at: '2026-12-28T00:00:00Z',
        runs: [
          {
            run_id: 'run-1',
            state: 'NEEDS_HUMAN',
            stop_reason: 'TERMINATION_UNCONFIRMED',
            base_sha: 'b'.repeat(40),
            policy_digest: 'c'.repeat(64),
          },
        ],
      },
    ],
    next_cursor: '',
  },
}
const routes = [
  ['/workspace', 'Workspace'],
  ['/workspace?tab=members', 'Workspace'],
  ['/workspace?tab=connections', 'Workspace'],
  ['/inbox', 'Inbox'],
  ['/tasks', 'Tasks'],
  ['/tasks/task-1', 'Task task-1…sk-1'],
  ['/runs', 'Runs'],
  ['/runs/run-1', 'Run run-1'],
  ['/providers', 'AI Providers'],
  ['/usage', 'Usage'],
  ['/settings', 'Settings'],
  ['/settings?tab=notifications', 'Settings'],
  ['/preview', 'Your work, with clear checkpoints'],
  ['/preview/review', 'Tasks from GitHub #42'],
  ['/preview/runs/preview-credit-02', 'Prevent duplicate event credit, verified candidate'],
]

async function mockApi(page: Page) {
  await page.route('**/v1/ui/**', (route) => {
    const body = replies[new URL(route.request().url()).pathname.replace('/v1/ui/', '')]
    return route.fulfill({ status: body ? 200 : 404, json: body ?? {} })
  })
}

test('fits every screen without horizontal page scrolling', async ({ page }, testInfo) => {
  await mockApi(page)
  const sizes =
    testInfo.project.name === 'mobile'
      ? [{ width: 390, height: 844 }]
      : [
          { width: 1344, height: 756 },
          { width: 1440, height: 900 },
        ]
  for (const size of sizes) {
    await page.setViewportSize(size)
    for (const [path, heading] of routes) {
      await page.goto(path)
      await expect(page.getByRole('heading', { level: 1, name: heading })).toBeVisible()
      expect(
        await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth),
        `${path} at ${size.width}px`,
      ).toBe(true)
    }
  }
})

test('collapses the navigation and keeps the quarantined run blocked', async ({
  page,
}, testInfo) => {
  await mockApi(page)
  await page.goto('/')
  const menu = page.getByRole('button', { name: 'Menu', exact: true })
  if (testInfo.project.name === 'mobile') {
    await expect(menu).toBeVisible()
    await expect(page.getByRole('navigation', { name: 'Main navigation' })).toBeHidden()
    await menu.click()
  } else {
    await page.getByRole('button', { name: 'Collapse sidebar' }).click()
    await page.getByRole('button', { name: 'Expand sidebar' }).click()
  }
  await page.getByRole('link', { name: 'Runs', exact: true }).click()
  await expect(page.getByRole('main')).toBeFocused()
  await page.getByRole('link', { name: /run-1…un-1/ }).click()
  await expect(page.getByText('Stop uncertain, run quarantined')).toBeVisible()
  for (const name of ['Retry', 'Reassign provider', 'Cancel run']) {
    await expect(page.getByRole('button', { name, exact: true })).toBeDisabled()
  }
})
