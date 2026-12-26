import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter } from 'react-router'
import { expect, it, vi } from 'vitest'
import { App } from '../../app/App'
import { AppProviders } from '../../app/AppProviders'

function open(path: string) {
  render(
    <AppProviders>
      <MemoryRouter initialEntries={[path]}>
        <App />
      </MemoryRouter>
    </AppProviders>,
  )
}

it('separates assignments, memberships and project context across demo personas', async () => {
  const fetch = vi.spyOn(globalThis, 'fetch')
  const user = userEvent.setup()
  open('/my-tasks?user=an&project=all')
  expect(screen.getByRole('link', { name: 'Prevent duplicate event credits' })).toBeVisible()
  expect(
    screen.queryByRole('link', { name: 'Validate negative credit amounts' }),
  ).not.toBeInTheDocument()
  expect(screen.queryByRole('link', { name: 'Explain local setup' })).not.toBeInTheDocument()
  await user.selectOptions(screen.getByLabelText('Demo member'), 'binh')
  expect(screen.getByRole('link', { name: 'Validate negative credit amounts' })).toBeVisible()
  expect(screen.getByRole('link', { name: 'Explain local setup' })).toBeVisible()
  expect(screen.queryByRole('link', { name: 'Clarify invoice totals' })).not.toBeInTheDocument()
  await user.selectOptions(screen.getByLabelText('Project scope'), 'credit')
  expect(screen.getByRole('heading', { name: 'Project tasks' })).toBeVisible()
  expect(screen.queryByRole('link', { name: 'Explain local setup' })).not.toBeInTheDocument()
  await user.selectOptions(screen.getByLabelText('Assignee'), 'an')
  await user.click(screen.getByRole('link', { name: 'Prevent duplicate event credits' }))
  expect(screen.getByRole('heading', { name: 'Responsibility' })).toBeVisible()
  expect(screen.getByText('Requester')).toBeVisible()
  expect(screen.getByText('Designated approver')).toBeVisible()
  expect(screen.getByRole('button', { name: 'Real approval unavailable' })).toBeDisabled()
  expect(fetch).not.toHaveBeenCalled()
})

it('shows an honest empty result and restores filters', async () => {
  const user = userEvent.setup()
  open('/tasks?user=an&project=credit')
  await user.type(screen.getByLabelText('Search tasks'), 'no such task')
  expect(screen.getByRole('heading', { name: 'No matching tasks' })).toBeVisible()
  await user.click(screen.getByRole('button', { name: 'Clear filters' }))
  expect(screen.getByRole('link', { name: 'Document event replay policy' })).toBeVisible()
  await user.selectOptions(screen.getByLabelText('Status'), 'Queued')
  expect(
    screen.queryByRole('link', { name: 'Prevent duplicate event credits' }),
  ).not.toBeInTheDocument()
})

it.each([
  '/projects/docs/tasks/DC-301?user=an',
  '/projects/credit/tasks/BL-201?user=an',
  '/projects/credit/tasks/unknown?user=an',
])('rejects an unavailable or mismatched fixture detail: %s', (path) => {
  open(path)
  expect(screen.getByRole('heading', { name: 'Task unavailable' })).toBeVisible()
  expect(screen.queryByRole('heading', { name: 'Responsibility' })).not.toBeInTheDocument()
})

it('does not broaden an invalid project scope to all projects', () => {
  open('/tasks?user=an&project=docs')
  expect(screen.getByText(/Project unavailable for this demo member/)).toBeVisible()
  expect(screen.queryByRole('link', { name: 'Explain local setup' })).not.toBeInTheDocument()
})
