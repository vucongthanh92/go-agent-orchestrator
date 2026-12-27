import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter } from 'react-router'
import { expect, it, vi } from 'vitest'
import { App } from '../../app/App'
import { AppProviders } from '../../app/AppProviders'

function open() {
  render(
    <AppProviders>
      <MemoryRouter initialEntries={['/inbox']}>
        <App />
      </MemoryRouter>
    </AppProviders>,
  )
}
const session = {
  project_id: 'project-1',
  user_id: 'owner-1',
  display_name: 'Local owner',
  organization: 'Local studio',
  repository: 'https://github.com/fixture/repo',
  csrf_token: 'synthetic-csrf',
  expires_at: '2099-01-01T00:00:00Z',
}
const item = {
  id: 'item-1',
  source_id: 'source-1',
  external_id: '123',
  revision: 'a'.repeat(64),
  needs_sync: false,
  updated_at: '2026-12-28T00:00:00Z',
  snapshot: {
    title: 'Fix repeated delivery',
    body: '<script>not executable</script>',
    key: '7',
    state: 'open',
    url: 'https://github.com/fixture/repo/issues/7',
  },
}
const receipt = { task_id: 'task-1', run_id: 'run-1', state: 'QUEUED' }
function backend(commitOnError = false) {
  let paired = false
  let linked = false
  const writes: RequestInit[] = []
  const fetch = vi.spyOn(globalThis, 'fetch').mockImplementation(async (input, init) => {
    const path = String(input)
    const reply = (body: unknown, status = 200) => new Response(JSON.stringify(body), { status })
    if (path.endsWith('/session')) {
      if (init?.method === 'POST') {
        paired = true
        return reply(session)
      }
      return reply(paired ? session : {}, paired ? 200 : 401)
    }
    if (path.endsWith('/sources'))
      return reply({
        sources: [
          {
            id: 'source-1',
            provider: 'github',
            origin: 'https://github.com',
            container_id: '123',
            enabled: true,
            deliveries: 1,
            last_received: '2026-12-28T00:00:00Z',
            receiver_url:
              'http://127.0.0.1:8082/webhooks/github/00000000-0000-0000-0000-000000000044',
          },
        ],
      })
    if (path.endsWith('/inbox'))
      return reply({
        items: [
          {
            ...item,
            ...(linked
              ? { task_id: receipt.task_id, run_id: receipt.run_id, task_state: receipt.state }
              : {}),
          },
        ],
        next_cursor: '',
      })
    if (path.endsWith('/tasks')) {
      writes.push(init!)
      if (writes.length === 1) {
        linked = commitOnError
        return reply({}, 503)
      }
      linked = true
      return reply(receipt, 202)
    }
    if (path.endsWith('/logout')) {
      paired = false
      return reply({ status: 'disconnected' })
    }
    return reply({}, 404)
  })
  return { writes, fetch }
}
async function pair() {
  const user = userEvent.setup()
  await waitFor(() => expect(screen.getByLabelText('One-time pairing code')).toBeEnabled())
  await user.type(screen.getByLabelText('One-time pairing code'), 'c'.repeat(48))
  await user.click(screen.getByRole('button', { name: 'Pair browser' }))
  await screen.findByText('Local Inbox loaded', { exact: true })
  return user
}

it('shows unavailable rather than fabricated connections when the local API is disabled', async () => {
  vi.spyOn(globalThis, 'fetch').mockResolvedValue(new Response('{}', { status: 404 }))
  open()
  await screen.findByText('Local Inbox API unavailable.', { exact: true })
  expect(screen.getByRole('button', { name: 'Pair browser' })).toBeDisabled()
  expect(screen.queryByRole('button', { name: 'Create queued task' })).not.toBeInTheDocument()
  expect(screen.queryByLabelText('Demo member')).not.toBeInTheDocument()
})

it('requires explicit review and preserves the same frozen request after an uncertain result', async () => {
  const { writes, fetch } = backend()
  open()
  const user = await pair()
  expect(writes).toHaveLength(0)
  await user.click(screen.getByRole('button', { name: /Fix repeated delivery/ }))
  expect(screen.getByText('<script>not executable</script>')).toBeVisible()
  await user.type(screen.getByLabelText('Immutable base SHA'), 'b'.repeat(40))
  expect(screen.getByRole('button', { name: 'Create queued task' })).toBeDisabled()
  await user.click(screen.getByRole('checkbox'))
  await user.click(screen.getByRole('button', { name: 'Create queued task' }))
  await screen.findByRole('alert')
  expect(writes).toHaveLength(1)
  await user.click(screen.getByRole('button', { name: 'Refresh Inbox' }))
  await waitFor(() => expect(screen.getByRole('checkbox')).toBeEnabled())
  expect(screen.getByRole('button', { name: 'Retry same task request' })).toBeDisabled()
  await user.click(screen.getByRole('checkbox'))
  await user.click(screen.getByRole('button', { name: 'Retry same task request' }))
  await screen.findByText('Task already created · QUEUED', { exact: true })
  expect(writes).toHaveLength(2)
  expect(writes[0].body).toEqual(writes[1].body)
  expect(new Headers(writes[0].headers).get('Idempotency-Key')).toBe(
    new Headers(writes[1].headers).get('Idempotency-Key'),
  )
  expect(new Headers(writes[0].headers).get('X-CSRF-Token')).toBe('synthetic-csrf')
  for (const [path, init] of fetch.mock.calls) {
    expect(String(path)).toMatch(/^\/v1\/ui\//)
    expect(init?.credentials).toBe('same-origin')
    expect(new Headers(init?.headers).has('Authorization')).toBe(false)
  }
  expect(localStorage.length + sessionStorage.length).toBe(0)
})

it('reconciles a committed task after a lost response without another creation call', async () => {
  const { writes } = backend(true)
  open()
  const user = await pair()
  await user.click(screen.getByRole('button', { name: /Fix repeated delivery/ }))
  await user.type(screen.getByLabelText('Immutable base SHA'), 'b'.repeat(40))
  await user.click(screen.getByRole('checkbox'))
  await user.click(screen.getByRole('button', { name: 'Create queued task' }))
  await screen.findByRole('alert')
  await user.click(screen.getByRole('button', { name: 'Refresh Inbox' }))
  await screen.findByText('Task already created · QUEUED', { exact: true })
  expect(writes).toHaveLength(1)
  expect(screen.queryByRole('button', { name: 'Retry same task request' })).not.toBeInTheDocument()
})
