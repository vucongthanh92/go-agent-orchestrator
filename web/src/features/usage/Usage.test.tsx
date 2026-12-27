import { render, screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter } from 'react-router'
import { expect, it, vi } from 'vitest'
import { App } from '../../app/App'
import { AppProviders } from '../../app/AppProviders'
import { budget, ledger, totals } from './model'

function open(path: string) {
  render(
    <AppProviders>
      <MemoryRouter initialEntries={[path]}>
        <App />
      </MemoryRouter>
    </AppProviders>,
  )
}

it('retains cancelled run usage and subtracts reservations without negative remaining', () => {
  expect(totals(ledger.filter((entry) => entry.taskId === 'BL-202'))).toEqual({
    input: 3400,
    output: 1000,
    total: 4400,
  })
  expect(budget(12000, 6200, 2000)).toEqual({ remaining: 3800, overage: 0 })
  expect(budget(1000, 1200, 100)).toEqual({ remaining: 0, overage: 300 })
  expect(totals([])).toEqual({ input: 0, output: 0, total: 0 })
})

it('shows task usage by agent without inventing provider balance', () => {
  open('/projects/credit/tasks/CR-102?user=an')
  const section = screen.getByRole('heading', { name: 'Task token usage' }).closest('section')!
  expect(within(section).getByText('6,200')).toBeVisible()
  expect(within(section).getByText('3,800')).toBeVisible()
  expect(within(section).getByText(/4,400 tokens · input/)).toBeVisible()
  expect(within(section).getByText(/1,800 tokens · input/)).toBeVisible()
  expect(within(section).getByText(/Task lifetime budget does not reset/)).toBeVisible()
})

it('scopes project-agent budgets and labels reset history as synthetic', async () => {
  const fetch = vi.spyOn(globalThis, 'fetch')
  const user = userEvent.setup()
  open('/usage?user=an&project=credit')
  expect(screen.getByRole('heading', { name: 'Tokens & budgets' })).toBeVisible()
  expect(screen.getByText('8,600')).toBeVisible()
  expect(screen.getByText('7,700 tokens')).toBeVisible()
  expect(screen.getByText('3,700 tokens')).toBeVisible()
  expect(screen.getByText('Provider quota unavailable.')).toBeVisible()
  expect(
    screen.queryByRole('heading', { name: 'Developer Docs · agent budgets' }),
  ).not.toBeInTheDocument()
  await user.click(screen.getAllByText('Budget reset history')[0])
  expect(screen.getAllByText(/Scheduled daily budget rollover/)[0]).toBeVisible()
  await user.selectOptions(screen.getByLabelText('Project scope'), 'billing')
  expect(screen.getByRole('heading', { name: 'Tokens & budgets' })).toBeVisible()
  expect(screen.getByText('9,000')).toBeVisible()
  expect(screen.queryByRole('link', { name: /CR-101/ })).not.toBeInTheDocument()
  expect(fetch).not.toHaveBeenCalled()
})
