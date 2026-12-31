import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter } from 'react-router'
import { expect, it } from 'vitest'
import { App } from '../../app/App'
import { AppProviders } from '../../app/AppProviders'
import { alpha, beta, liveApi, run, task } from '../../test/liveApi'

function open(path: string) {
  render(
    <AppProviders>
      <MemoryRouter initialEntries={[path]}>
        <App />
      </MemoryRouter>
    </AppProviders>,
  )
}
const post = (calls: ReturnType<typeof liveApi>) =>
  calls.filter(({ init }) => init?.method && init.method !== 'GET')

it('counts real work in the project overview and marks runs that need the owner', async () => {
  liveApi({
    tasks: {
      [alpha]: [
        task('task-1', run('run-1', 'WAITING_PLAN_APPROVAL')),
        task('task-2', run('run-2', 'IMPLEMENTING')),
        task('task-3', run('run-3', 'NEEDS_HUMAN'), run('run-4', 'QUEUED')),
      ],
    },
  })
  open('/')
  expect(await screen.findByRole('heading', { level: 1, name: 'Workspace' })).toBeVisible()
  const overview = await screen.findByRole('tabpanel', { name: 'Overview' })
  // A task counts by its latest run, so the stopped first attempt of task-3 is not included.
  await waitFor(() =>
    expect(within(overview).getByText('Needs attention').parentElement).toHaveTextContent(
      /^Needs attention 1/,
    ),
  )
  expect(within(overview).getByText('Running').parentElement).toHaveTextContent(/^Running 1/)
  expect(screen.getByTitle('1 runs need you')).toBeVisible()
})

it('says unavailable instead of zero when records cannot be read', async () => {
  liveApi({ fail: (path) => path.includes('/history') })
  open('/runs')
  expect(await screen.findByRole('alert')).toHaveTextContent('Runs unavailable')
  expect(screen.getByText('Awaiting decision').parentElement).toHaveTextContent(
    'Awaiting decision Unavailable',
  )
  expect(screen.queryByTitle(/runs need you/)).not.toBeInTheDocument()
})

it('shows finished steps only for a run whose stage is known', async () => {
  liveApi({
    tasks: {
      [alpha]: [
        task('task-1', run('run-1', 'VERIFYING')),
        task('task-2', run('run-2', 'NEEDS_HUMAN', { stop_reason: 'QUOTA' })),
      ],
    },
  })
  open('/runs')
  const verifying = await screen.findByRole('row', { name: /task-1/ })
  expect(within(verifying).getByText('3 / 6 steps')).toBeVisible()
  const stopped = screen.getByRole('row', { name: /task-2/ })
  expect(within(stopped).getAllByText('Unavailable')).toHaveLength(2)
  expect(within(stopped).queryByRole('progressbar')).not.toBeInTheDocument()
})

it('shows only the new project after a confirmed switch', async () => {
  const calls = liveApi({
    tasks: {
      [alpha]: [task('task-a', run('run-a', 'QUEUED'))],
      [beta]: [task('task-b', run('run-b', 'FAILED', { stop_reason: 'TIMEOUT' }))],
    },
    titles: { 'task-a': 'Alpha work', 'task-b': 'Beta work' },
  })
  open('/tasks')
  expect(await screen.findByRole('link', { name: 'Alpha work' })).toBeVisible()
  const user = userEvent.setup()
  const scope = screen.getByLabelText('Active project')
  expect(within(scope).getByRole('option', { name: 'Gamma (no repository)' })).toBeDisabled()
  await user.selectOptions(scope, beta)
  expect(await screen.findByRole('link', { name: 'Beta work' })).toBeVisible()
  expect(screen.queryByRole('link', { name: 'Alpha work' })).not.toBeInTheDocument()
  expect(scope).toHaveValue(beta)
  const [write] = post(calls)
  expect(write.path).toBe('onboarding/active-project')
  expect(new Headers(write.init?.headers).get('X-CSRF-Token')).toBe('csrf')
})

it('keeps the current project when the server rejects a switch', async () => {
  liveApi({ fail: (path) => path === 'onboarding/active-project' })
  open('/tasks')
  const user = userEvent.setup()
  const scope = await screen.findByLabelText('Active project')
  await user.selectOptions(scope, beta)
  expect(await screen.findByRole('alert')).toHaveTextContent('Project switch not confirmed')
  expect(scope).toHaveValue(alpha)
})

it('does not show a run that belongs to another project', async () => {
  liveApi({ tasks: { [beta]: [task('task-b', run('run-b', 'QUEUED'))] } })
  open('/runs/run-b')
  expect(
    await screen.findByRole('heading', { name: 'This run is not in the loaded records' }),
  ).toBeVisible()
})

it('shows the waiting gate and its digest but sends no approval', async () => {
  const digest = 'c'.repeat(64)
  const calls = liveApi({
    tasks: {
      [alpha]: [
        task(
          'task-1',
          run('run-1', 'CANCELLED'),
          run('run-2', 'WAITING_TEST_APPROVAL', { tests_digest: digest }),
        ),
      ],
    },
  })
  open('/runs/run-2')
  const inspector = await screen.findByRole('complementary', { name: 'Governance inspector' })
  expect(within(inspector).getByText('Waiting for your decision')).toBeVisible()
  expect(within(inspector).getByRole('button', { name: new RegExp(digest) })).toBeVisible()
  expect(within(inspector).getByRole('button', { name: 'Approve tests' })).toBeDisabled()
  expect(within(inspector).queryByRole('button', { name: 'Approve plan' })).not.toBeInTheDocument()
  expect(screen.getByText('2 of 2')).toBeVisible()
  const user = userEvent.setup()
  await user.click(screen.getByRole('tab', { name: 'Evidence' }))
  expect(screen.getByRole('heading', { name: 'Evidence unavailable' })).toBeVisible()
  expect(post(calls)).toHaveLength(0)
})

it('keeps an uncertain stop quarantined and never calls a cancel request finished', async () => {
  liveApi({
    tasks: {
      [alpha]: [
        task('task-1', run('run-1', 'NEEDS_HUMAN', { stop_reason: 'TERMINATION_UNCONFIRMED' })),
        task(
          'task-2',
          run('run-2', 'IMPLEMENTING', { cancel_requested_at: '2026-12-28T00:00:00Z' }),
        ),
        task('task-3', run('run-3', 'SOMETHING_NEW')),
      ],
    },
  })
  open('/runs')
  expect(await screen.findByText('Stop uncertain, quarantined')).toBeVisible()
  expect(screen.getByText('Cancel requested')).toBeVisible()
  expect(screen.getByText('SOMETHING_NEW')).toBeVisible()
  expect(screen.getByRole('button', { name: 'Failed or cancelled 0' })).toBeVisible()
  const user = userEvent.setup()
  await user.click(screen.getByRole('link', { name: /run-1…un-1/ }))
  expect(await screen.findByText('Stop uncertain, run quarantined')).toBeVisible()
  expect(screen.getByRole('button', { name: 'Retry' })).toBeDisabled()
  expect(screen.getAllByText('Unavailable').length).toBeGreaterThan(5)
})

it('keeps an unconfirmed task request when the form is hidden and opened again', async () => {
  const calls = liveApi()
  open('/tasks')
  const user = userEvent.setup()
  await user.click(await screen.findByRole('button', { name: '+ Manual task' }))
  await user.type(screen.getByLabelText('Task title'), 'Manual work')
  await user.type(screen.getByLabelText('Task description'), 'Details')
  await user.type(screen.getByLabelText('Commit SHA'), 'a'.repeat(40))
  await user.click(screen.getByRole('button', { name: 'Create task' }))
  await screen.findByRole('button', { name: 'Retry same request' })
  await user.click(screen.getByRole('button', { name: 'Hide task form' }))
  await user.click(screen.getByRole('button', { name: '+ Manual task' }))
  await user.click(screen.getByRole('button', { name: 'Retry same request' }))
  await waitFor(() => expect(post(calls)).toHaveLength(2))
  const [first, second] = post(calls)
  expect(second.init?.body).toBe(first.init?.body)
  expect(new Headers(second.init?.headers).get('Idempotency-Key')).toBe(
    new Headers(first.init?.headers).get('Idempotency-Key'),
  )
})

it('removes project data from the screen after sign-out', async () => {
  liveApi({ tasks: { [alpha]: [task('task-1', run('run-1', 'QUEUED'))] } })
  open('/settings?tab=security')
  const user = userEvent.setup()
  await user.click(await screen.findByRole('button', { name: 'Sign out' }))
  await screen.findByRole('heading', { name: 'Your workspace starts here' })
  await user.click(screen.getByRole('link', { name: 'Tasks' }))
  expect(await screen.findByRole('heading', { name: 'Sign in to see your projects' })).toBeVisible()
  expect(screen.queryByLabelText('Active project')).not.toBeInTheDocument()
})

it('moves between project tabs with the keyboard and keeps typed input', async () => {
  liveApi()
  open('/workspace?tab=connections')
  const user = userEvent.setup()
  await user.click(await screen.findByRole('tab', { name: 'Overview' }))
  await user.click(await screen.findByRole('button', { name: 'Edit project' }))
  const name = screen.getByLabelText('New project name')
  await user.clear(name)
  await user.type(name, 'Draft name')
  await user.click(screen.getByRole('tab', { name: 'Overview' }))
  await user.keyboard('{End}')
  expect(screen.getByRole('tab', { name: 'Connections' })).toHaveFocus()
  expect(screen.getByRole('heading', { name: 'Repository connected' })).toBeVisible()
  await user.keyboard('{Home}')
  expect(screen.getByLabelText('New project name')).toHaveValue('Draft name')
})

it('opens tasks from a project name only after the server confirms the switch', async () => {
  const calls = liveApi({
    tasks: { [beta]: [task('task-b', run('run-b', 'QUEUED'))] },
    titles: { 'task-b': 'Beta work' },
  })
  open('/workspace')
  const user = userEvent.setup()
  const tree = await screen.findByRole('region', { name: 'Organizations' })
  expect(within(tree).getByRole('button', { name: /^Gamma/ })).toBeDisabled()
  await user.click(within(tree).getByRole('button', { name: 'Beta' }))
  expect(await screen.findByRole('link', { name: 'Beta work' })).toBeVisible()
  expect(screen.getByLabelText('Active project')).toHaveValue(beta)
  expect(post(calls).map(({ path }) => path)).toEqual(['onboarding/active-project'])
})

it('manages another project without changing the active one', async () => {
  const calls = liveApi()
  open('/workspace')
  const user = userEvent.setup()
  await user.click(await screen.findByRole('button', { name: 'Manage Beta' }))
  expect(screen.getByRole('heading', { level: 2, name: 'Beta' })).toBeVisible()
  expect(screen.getByLabelText('Active project')).toHaveValue(alpha)
  await user.click(screen.getByRole('tab', { name: 'Members' }))
  expect(screen.getByText(/Local v1 supports the owner only/)).toBeVisible()
  expect(post(calls)).toHaveLength(0)
})

it.each([
  ['/settings?section=integrations', 'Connections'],
  ['/settings?section=execution', 'Policies'],
  ['/settings?section=history', 'Overview'],
])('keeps the old settings link %s working', async (path, tab) => {
  liveApi()
  open(path)
  expect(await screen.findByRole('tab', { name: tab })).toHaveAttribute('aria-selected', 'true')
})
