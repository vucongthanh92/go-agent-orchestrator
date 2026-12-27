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

it('keeps one preview identity and distinct assignment and project context', async () => {
  const fetch = vi.spyOn(globalThis, 'fetch')
  const user = userEvent.setup()
  open('/my-tasks?user=an&project=all')
  expect(screen.getByRole('link', { name: 'Prevent duplicate event credits' })).toBeVisible()
  expect(
    screen.queryByRole('link', { name: 'Validate negative credit amounts' }),
  ).not.toBeInTheDocument()
  expect(screen.queryByRole('link', { name: 'Explain local setup' })).not.toBeInTheDocument()
  expect(screen.queryByLabelText('Demo member')).not.toBeInTheDocument()
  expect(screen.getByText('Preview owner: An Nguyen')).toBeVisible()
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
  expect(screen.getByText(/Project unavailable for the preview owner/)).toBeVisible()
  expect(screen.queryByRole('link', { name: 'Explain local setup' })).not.toBeInTheDocument()
})

// A URL is navigation state, never the source of the signed-in identity.
it('ignores a forged identity in a bookmarked URL', () => {
  open('/my-tasks?user=binh&project=all')
  expect(screen.getByText('Preview owner: An Nguyen')).toBeVisible()
  expect(screen.getByRole('link', { name: 'Clarify invoice totals' })).toBeVisible()
  expect(screen.queryByRole('link', { name: 'Explain local setup' })).not.toBeInTheDocument()
  expect(screen.queryByLabelText('Demo member')).not.toBeInTheDocument()
})
