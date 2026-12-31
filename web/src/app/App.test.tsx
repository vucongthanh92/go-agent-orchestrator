import { render, screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter } from 'react-router'
import { describe, expect, it, vi } from 'vitest'
import { App } from './App'
import { AppProviders } from './AppProviders'

function renderApp(path = '/preview') {
  return render(
    <AppProviders>
      <MemoryRouter initialEntries={[path]}>
        <App />
      </MemoryRouter>
    </AppProviders>,
  )
}

describe('read-only workspace', () => {
  it('navigates to the preview without requests or approval authority', async () => {
    const fetch = vi.spyOn(globalThis, 'fetch')
    const user = userEvent.setup()
    renderApp()
    await user.click(screen.getByRole('link', { name: 'Explore the run preview' }))
    expect(
      await screen.findByRole('heading', { name: 'Prevent duplicate event credit' }),
    ).toBeVisible()
    expect(screen.getByRole('main')).toHaveFocus()
    for (const name of ['Approve plan', 'Approve tests', 'Authorize publication']) {
      expect(screen.getByRole('button', { name })).toBeDisabled()
    }
    const explanation = screen.getByRole('button', { name: 'Why are actions unavailable?' })
    await user.click(explanation)
    expect(explanation).toHaveAttribute('aria-expanded', 'true')
    expect(screen.getByText(/Only the Go API can validate/)).toBeVisible()
    expect(fetch).not.toHaveBeenCalled()
    fetch.mockRestore()
  })

  it('does not invent a run when the route ID is unknown', async () => {
    renderApp('/preview/runs/not-a-preview')
    expect(await screen.findByRole('heading', { name: 'Preview run not found' })).toBeVisible()
    expect(screen.queryByRole('button', { name: 'Approve plan' })).not.toBeInTheDocument()
  })

  it('removes learning from navigation and keeps provider controls out of the browser', async () => {
    vi.spyOn(globalThis, 'fetch').mockResolvedValue(new Response('{}', { status: 404 }))
    const user = userEvent.setup()
    renderApp()
    expect(screen.queryByRole('link', { name: 'Learning React' })).not.toBeInTheDocument()
    await user.click(screen.getByRole('link', { name: 'AI Providers' }))
    expect(screen.getByText(/does not load tokens, edit policy/)).toBeVisible()
    expect(screen.queryByRole('textbox')).not.toBeInTheDocument()
    expect(screen.getAllByText('Not verified')).toHaveLength(4)
  })

  it.each([
    ['/demo', 'Interactive demo'],
    ['/my-tasks?project=all', 'My Tasks'],
    ['/tasks?project=credit', 'Project tasks'],
    ['/usage?project=credit', 'Tokens & budgets'],
    ['/runs/preview-credit-01', 'Prevent duplicate event credit'],
    ['/projects/credit/tasks/CR-101', 'Prevent duplicate event credits'],
  ])('keeps the old sample link %s working without an API call', async (path, heading) => {
    const fetch = vi.spyOn(globalThis, 'fetch')
    renderApp(path)
    expect(await screen.findByRole('heading', { level: 1, name: heading })).toBeVisible()
    expect(screen.getByText('Synthetic preview', { selector: 'strong' })).toBeVisible()
    expect(fetch).not.toHaveBeenCalled()
  })

  it('shows the seven menu entries in the agreed order', () => {
    renderApp()
    const menu = screen.getByRole('navigation', { name: 'Main navigation' })
    expect(
      within(menu)
        .getAllByRole('link')
        .map((link) => link.textContent),
    ).toEqual([
      'Workspace',
      'Inbox',
      'Tasks',
      'Runs',
      'AI Providers',
      'Usage',
      'Settings',
      'Synthetic preview',
    ])
  })

  it('keeps the sample task review disabled and offline', async () => {
    const fetch = vi.spyOn(globalThis, 'fetch')
    const user = userEvent.setup()
    renderApp('/preview/review')
    await user.click(screen.getByRole('checkbox', { name: 'CR-102, 2 points' }))
    for (const name of ['Approve 2 tasks', 'Request changes', 'Reject'])
      expect(screen.getByRole('button', { name })).toBeDisabled()
    expect(fetch).not.toHaveBeenCalled()
  })

  it('does not expose the removed learning route', () => {
    renderApp('/learn')
    expect(screen.getByRole('heading', { name: 'Page not found' })).toBeVisible()
  })
})

it.each(['/workspace', '/', '/onboarding'])(
  'opens Workspace and keeps legacy setup entry %s compatible',
  async (path) => {
    vi.spyOn(globalThis, 'fetch').mockImplementation(async (input) => {
      const body = String(input).endsWith('/auth/github')
        ? {
            configured: true,
            setup_required: false,
            session: {
              display_name: 'Workspace owner',
              csrf_token: 'synthetic-csrf',
              active_project_id: null,
            },
          }
        : {
            organizations: [{ id: 'org-1', name: 'My organization', name_version: 0 }],
            projects: [],
          }
      return new Response(JSON.stringify(body))
    })
    renderApp(path)
    expect(await screen.findByRole('heading', { level: 1, name: 'Workspace' })).toBeVisible()
    expect(await screen.findByText('Workspace owner', { exact: true })).toBeVisible()
    expect(screen.getByRole('link', { name: 'Workspace' })).toHaveAttribute('aria-current', 'page')
    expect(screen.queryByRole('link', { name: 'Workspace setup' })).not.toBeInTheDocument()
    expect(screen.getByRole('button', { name: '+ Organization' })).toBeVisible()
    expect(screen.queryByText('Sample runs')).not.toBeInTheDocument()
    expect(screen.queryByLabelText('Project scope')).not.toBeInTheDocument()
  },
)

it('offers GitHub sign-in from Workspace without substituting preview data', async () => {
  vi.spyOn(globalThis, 'fetch').mockResolvedValue(
    new Response(JSON.stringify({ configured: true, setup_required: false, session: null })),
  )
  renderApp('/')
  expect(await screen.findByRole('link', { name: 'Sign in with GitHub' })).toBeVisible()
  expect(screen.queryByRole('button', { name: 'Create organization' })).not.toBeInTheDocument()
  expect(screen.queryByText('Sample runs')).not.toBeInTheDocument()
  expect(
    screen.getByRole('link', { name: 'Explore the synthetic workspace preview' }),
  ).toHaveAttribute('href', '/preview')
})
