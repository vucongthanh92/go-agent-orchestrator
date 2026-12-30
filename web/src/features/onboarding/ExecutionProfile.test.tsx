import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, expect, it, vi } from 'vitest'
import { ExecutionProfile } from './ExecutionProfile'

const limits = {
  max_files: 2000,
  max_bytes: 16777216,
  check_timeout_seconds: 300,
  memory_mb: 1024,
  processes: 128,
  max_repairs: 1,
}
const settings = {
  go_version: '1.27.5',
  module_dir: '.',
  checks: [['go', 'test', './...']],
  allowed_paths: ['.'],
  denied_paths: [],
  limits,
}
const initial = {
  configured: false,
  revision: 1,
  profile: { repository_id: 701, target_branch: 'main', ...settings },
}

afterEach(() => vi.restoreAllMocks())

function serve(...replies: Response[]) {
  const writes: RequestInit[] = []
  vi.spyOn(globalThis, 'fetch').mockImplementation(async (_input, init) => {
    if (init?.method !== 'POST') return new Response(JSON.stringify(initial))
    writes.push(init)
    return replies.shift()!
  })
  render(<ExecutionProfile project="project-1" csrf="synthetic-csrf" disabled={false} />)
  return writes
}

it('sends argument lists after approval and reuses the key for an uncertain save', async () => {
  const saved = { ...initial, configured: true, revision: 2 }
  const writes = serve(new Response('{}', { status: 503 }), new Response(JSON.stringify(saved)))
  const user = userEvent.setup()
  const checks = await screen.findByLabelText('Checks, one command per line')
  expect(screen.getByText(/Tasks stay in handoff mode/)).toBeInTheDocument()
  await user.type(checks, '\n  go vet   ./...')
  const save = screen.getByRole('button', { name: 'Save execution profile' })
  expect(save).toBeDisabled()
  await user.click(screen.getByRole('checkbox', { name: /^Approve this profile/ }))
  await user.click(save)
  expect(await screen.findByRole('alert')).toHaveTextContent('Retry the same profile')
  await user.click(save)
  await waitFor(() => expect(writes).toHaveLength(2))
  expect(await screen.findByText(/Saved as policy revision 2/)).toBeInTheDocument()
  expect(JSON.parse(String(writes[0].body))).toEqual({
    expected_revision: 1,
    settings: {
      ...settings,
      checks: [
        ['go', 'test', './...'],
        ['go', 'vet', './...'],
      ],
    },
  })
  const keys = writes.map((write) => new Headers(write.headers).get('Idempotency-Key'))
  expect(keys[0]).toBeTruthy()
  expect(keys[0]).toBe(keys[1])
  expect(save).toBeDisabled()
})

it('shows why the server rejected a profile and requires approval after an edit', async () => {
  serve(
    new Response('{"error":"invalid execution profile: path \\".github\\" is always protected"}', {
      status: 422,
    }),
  )
  const user = userEvent.setup()
  const allowed = await screen.findByLabelText('Allowed paths, one per line')
  await user.clear(allowed)
  await user.type(allowed, '.github')
  const approve = screen.getByRole('checkbox', { name: /^Approve this profile/ })
  await user.click(approve)
  await user.click(screen.getByRole('button', { name: 'Save execution profile' }))
  expect(await screen.findByRole('alert')).toHaveTextContent('is always protected')
  await user.clear(allowed)
  expect(approve).not.toBeChecked()
})
