import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { expect, it, vi } from 'vitest'
import { LifecycleControl } from './LifecycleControl'
import { ProjectHistory } from './ProjectHistory'
const view = { name: 'Personal project', lifecycle_version: 0, archived_at: null, blockers: [] }
function mount(changed = vi.fn().mockResolvedValue(undefined)) {
  const working = vi.fn()
  render(
    <LifecycleControl
      kind="project"
      resource={{ id: 'project-1', archived_at: null }}
      csrf="synthetic-csrf"
      disabled={false}
      onWorking={working}
      onChanged={changed}
    />,
  )
  return { changed, working }
}
it('shows stop blockers and never sends an archive before they are resolved', async () => {
  const fetch = vi
    .spyOn(globalThis, 'fetch')
    .mockResolvedValue(
      new Response(JSON.stringify({ ...view, blockers: [{ code: 'unconfirmed_stop', count: 1 }] })),
    )
  const { working } = mount()
  const user = userEvent.setup()
  await user.click(screen.getByRole('button', { name: 'Archive project' }))
  await screen.findByText('Runtime stop not confirmed: 1')
  expect(screen.getByRole('button', { name: 'Confirm archive' })).toBeDisabled()
  expect(screen.getByLabelText('Type the name to archive')).toBeDisabled()
  await user.click(screen.getByRole('button', { name: 'Cancel' }))
  expect(fetch.mock.calls.every(([, init]) => !init?.method)).toBe(true)
  expect(working.mock.calls).toEqual([[true], [false]])
})
it('requires exact confirmation and retries an unknown result with one frozen intent', async () => {
  const writes: RequestInit[] = []
  vi.spyOn(globalThis, 'fetch').mockImplementation(async (_path, init) => {
    if (init?.method === 'POST') {
      writes.push(init)
      return new Response('{}', { status: writes.length === 1 ? 503 : 200 })
    }
    return new Response(JSON.stringify(view))
  })
  const { changed } = mount()
  const user = userEvent.setup()
  await user.click(screen.getByRole('button', { name: 'Archive project' }))
  const input = await screen.findByLabelText('Type the name to archive')
  await user.type(input, 'wrong')
  expect(screen.getByRole('button', { name: 'Confirm archive' })).toBeDisabled()
  await user.clear(input)
  await user.type(input, view.name)
  await user.click(screen.getByRole('button', { name: 'Confirm archive' }))
  await screen.findByRole('alert')
  expect(input).toBeDisabled()
  expect(changed).not.toHaveBeenCalled()
  await user.click(screen.getByRole('button', { name: 'Retry same request' }))
  await screen.findByRole('button', { name: 'Archive project' })
  expect(writes).toHaveLength(2)
  expect(writes[0].body).toBe(writes[1].body)
  expect(new Headers(writes[0].headers).get('Idempotency-Key')).toBe(
    new Headers(writes[1].headers).get('Idempotency-Key'),
  )
  expect(new Headers(writes[0].headers).get('X-CSRF-Token')).toBe('synthetic-csrf')
})
it('allows closing after permission changes without trapping workspace navigation', async () => {
  vi.spyOn(globalThis, 'fetch').mockImplementation(
    async (_path, init) =>
      new Response(JSON.stringify(view), { status: init?.method === 'POST' ? 403 : 200 }),
  )
  const { working } = mount()
  const user = userEvent.setup()
  await user.click(screen.getByRole('button', { name: 'Archive project' }))
  await user.type(await screen.findByLabelText('Type the name to archive'), view.name)
  await user.click(screen.getByRole('button', { name: 'Confirm archive' }))
  await screen.findByRole('alert')
  await user.click(screen.getByRole('button', { name: 'Cancel' }))
  expect(working).toHaveBeenLastCalledWith(false)
})
it('does not repeat a confirmed mutation when refreshing fails', async () => {
  const fetch = vi
    .spyOn(globalThis, 'fetch')
    .mockImplementation(
      async (_path, init) => new Response(JSON.stringify(init?.method === 'POST' ? {} : view)),
    )
  const changed = vi.fn().mockRejectedValueOnce(new Error('offline')).mockResolvedValue(undefined)
  mount(changed)
  const user = userEvent.setup()
  await user.click(screen.getByRole('button', { name: 'Archive project' }))
  await user.type(await screen.findByLabelText('Type the name to archive'), view.name)
  await user.click(screen.getByRole('button', { name: 'Confirm archive' }))
  await screen.findByText(/Change confirmed on the server/)
  await user.click(screen.getByRole('button', { name: 'Refresh workspaces' }))
  await waitFor(() => expect(changed).toHaveBeenCalledTimes(2))
  expect(fetch.mock.calls.filter(([, init]) => init?.method === 'POST')).toHaveLength(1)
})
it('loads retained task/run history without any mutation', async () => {
  const fetch = vi.spyOn(globalThis, 'fetch').mockResolvedValue(
    new Response(
      JSON.stringify({
        tasks: [
          {
            id: 'task-1',
            created_at: '2026-12-28T00:00:00Z',
            runs: [{ run_id: 'run-1', state: 'CANCELLED', stop_reason: '' }],
          },
        ],
        next_cursor: '',
      }),
    ),
  )
  render(<ProjectHistory project="project-1" />)
  const user = userEvent.setup()
  await user.click(screen.getByRole('button', { name: 'Load history' }))
  await screen.findByText('Run run-1 · CANCELLED')
  expect(fetch.mock.calls[0][0]).toBe('/v1/ui/workspace/projects/project-1/history')
  expect(fetch.mock.calls[0][1]?.method).toBeUndefined()
})
