import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { expect, it, vi } from 'vitest'
import { AppProviders } from '../../app/AppProviders'
import { SyncSources } from './SyncSources'

function api(connections: { provider: string }[], failSync = false) {
  const writes: { path: string; init: RequestInit }[] = []
  vi.spyOn(globalThis, 'fetch').mockImplementation(async (input, init) => {
    const path = String(input).replace('/v1/ui/', '')
    if (init?.method === 'POST') {
      writes.push({ path, init })
      return new Response('{}', { status: failSync ? 503 : 200 })
    }
    if (path === 'auth/github')
      return new Response(JSON.stringify({ session: { csrf_token: 'csrf' } }))
    if (path === 'onboarding')
      return new Response(JSON.stringify({ organizations: [], projects: [] }))
    return new Response(JSON.stringify({ connections, sync_enabled: true, sync: [] }))
  })
  render(
    <AppProviders>
      <SyncSources project="p1" />
    </AppProviders>,
  )
  return writes
}

it('requests one sync for each connected source and creates no task', async () => {
  const writes = api([{ provider: 'github' }, { provider: 'jira' }])
  const button = await screen.findByRole('button', { name: 'Sync sources' })
  await waitFor(() => expect(button).toBeEnabled())
  expect(writes).toHaveLength(0)
  await userEvent.setup().click(button)
  expect(await screen.findByRole('status')).toHaveTextContent('Sync queued')
  expect(writes.map(({ path }) => path)).toEqual([
    'workspace/projects/p1/task-sources/github/sync',
    'workspace/projects/p1/task-sources/jira/sync',
  ])
  expect(new Headers(writes[0].init.headers).get('X-CSRF-Token')).toBe('csrf')
})

it('does not report a failed sync request as queued', async () => {
  api([{ provider: 'github' }], true)
  const button = await screen.findByRole('button', { name: 'Sync sources' })
  await waitFor(() => expect(button).toBeEnabled())
  await userEvent.setup().click(button)
  expect(await screen.findByRole('status')).toHaveTextContent('not confirmed')
})

it('stays disabled without a connected source', async () => {
  api([])
  expect(await screen.findByRole('button', { name: 'Sync sources' })).toBeDisabled()
})
