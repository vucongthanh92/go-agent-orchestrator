import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter } from 'react-router'
import { describe, expect, it, vi } from 'vitest'
import { App } from './App'
import { AppProviders } from './AppProviders'

function renderApp(path = '/') {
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
    renderApp('/runs/not-a-preview')
    expect(await screen.findByRole('heading', { name: 'Preview run not found' })).toBeVisible()
    expect(screen.queryByRole('button', { name: 'Approve plan' })).not.toBeInTheDocument()
  })

  it('removes learning from navigation and keeps settings a placeholder', async () => {
    const user = userEvent.setup()
    renderApp()
    expect(screen.queryByRole('link', { name: 'Learning React' })).not.toBeInTheDocument()
    await user.click(screen.getByRole('link', { name: 'Policy & access' }))
    expect(screen.getByText(/does not load tokens, edit policy/)).toBeVisible()
    expect(screen.queryByRole('textbox')).not.toBeInTheDocument()
  })

  it('does not expose the removed learning route', () => {
    renderApp('/learn')
    expect(screen.getByRole('heading', { name: 'Page not found' })).toBeVisible()
  })
})
