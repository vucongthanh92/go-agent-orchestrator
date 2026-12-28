import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { expect, it, vi } from 'vitest'
import { EditName } from './EditName'

const resource = { id: 'org-1', name: 'Original studio', name_version: 0 }
function mount(onRefresh = vi.fn().mockResolvedValue(undefined)) {
  const onEditing = vi.fn()
  const result = render(
    <EditName
      kind="organization"
      resource={resource}
      csrf="synthetic-csrf"
      onEditing={onEditing}
      onRefresh={onRefresh}
    />,
  )
  return { ...result, onRefresh, onEditing }
}
it('prefills the current name, validates input and cancels without writing', async () => {
  const fetch = vi.spyOn(globalThis, 'fetch')
  const { onEditing } = mount()
  const user = userEvent.setup()
  await user.click(screen.getByRole('button', { name: 'Edit organization' }))
  const input = screen.getByLabelText('New organization name')
  expect(input).toHaveValue('Original studio')
  expect(screen.getByRole('button', { name: 'Save name' })).toBeDisabled()
  await user.clear(input)
  await user.type(input, '   ')
  expect(screen.getByRole('button', { name: 'Save name' })).toBeDisabled()
  await user.clear(input)
  await user.type(input, '界'.repeat(41))
  expect(screen.getByRole('button', { name: 'Save name' })).toBeDisabled()
  await user.click(screen.getByRole('button', { name: 'Cancel' }))
  expect(fetch).not.toHaveBeenCalled()
  expect(onEditing.mock.calls).toEqual([[true], [false]])
})
it('keeps one frozen request after an uncertain save and retries it explicitly', async () => {
  const writes: RequestInit[] = []
  const fetch = vi.spyOn(globalThis, 'fetch').mockImplementation(async (_input, init) => {
    writes.push(init!)
    return new Response(JSON.stringify({ id: 'org-1', name: 'Renamed studio', name_version: 1 }), {
      status: writes.length === 1 ? 503 : 200,
    })
  })
  const { onRefresh } = mount()
  const user = userEvent.setup()
  await user.click(screen.getByRole('button', { name: 'Edit organization' }))
  const input = screen.getByLabelText('New organization name')
  await user.clear(input)
  await user.type(input, 'Renamed studio')
  await user.click(screen.getByRole('button', { name: 'Save name' }))
  await screen.findByRole('alert')
  expect(input).toHaveAttribute('readonly')
  expect(onRefresh).not.toHaveBeenCalled()
  await user.click(screen.getByRole('button', { name: 'Retry same save' }))
  await screen.findByRole('button', { name: 'Edit organization' })
  expect(writes).toHaveLength(2)
  expect(writes[0].body).toBe(JSON.stringify({ name: 'Renamed studio', expected_version: 0 }))
  expect(writes[1].body).toBe(writes[0].body)
  expect(new Headers(writes[1].headers).get('Idempotency-Key')).toBe(
    new Headers(writes[0].headers).get('Idempotency-Key'),
  )
  expect(new Headers(writes[0].headers).get('X-CSRF-Token')).toBe('synthetic-csrf')
  expect(fetch.mock.calls[0][0]).toBe('/v1/ui/workspace/organizations/org-1')
  expect(writes[0].method).toBe('PATCH')
  expect(new Headers(writes[0].headers).has('Authorization')).toBe(false)
})
it('blocks automatic overwrite after a version conflict and offers refresh', async () => {
  const fetch = vi.spyOn(globalThis, 'fetch').mockResolvedValue(new Response('{}', { status: 409 }))
  const { onRefresh } = mount()
  const user = userEvent.setup()
  await user.click(screen.getByRole('button', { name: 'Edit organization' }))
  const input = screen.getByLabelText('New organization name')
  await user.clear(input)
  await user.type(input, 'Stale proposal')
  await user.click(screen.getByRole('button', { name: 'Save name' }))
  await screen.findByText(/This name or request changed elsewhere/)
  expect(input).toHaveValue('Stale proposal')
  expect(screen.getByRole('button', { name: 'Retry same save' })).toBeDisabled()
  await user.click(screen.getByRole('button', { name: 'Refresh current names' }))
  await screen.findByRole('button', { name: 'Edit organization' })
  expect(onRefresh).toHaveBeenCalledTimes(1)
  expect(fetch).toHaveBeenCalledTimes(1)
})
it('refreshes after a confirmed save without submitting another mutation', async () => {
  const fetch = vi.spyOn(globalThis, 'fetch').mockResolvedValue(new Response('{}'))
  const onRefresh = vi.fn().mockRejectedValueOnce(new Error('offline')).mockResolvedValue(undefined)
  mount(onRefresh)
  const user = userEvent.setup()
  await user.click(screen.getByRole('button', { name: 'Edit organization' }))
  await user.clear(screen.getByLabelText('New organization name'))
  await user.type(screen.getByLabelText('New organization name'), 'Saved studio')
  await user.click(screen.getByRole('button', { name: 'Save name' }))
  await screen.findByText(/Name saved on the server/)
  expect(screen.getByRole('button', { name: 'Retry same save' })).toBeDisabled()
  await user.click(screen.getByRole('button', { name: 'Refresh current names' }))
  await waitFor(() => expect(onRefresh).toHaveBeenCalledTimes(2))
  expect(fetch).toHaveBeenCalledTimes(1)
})
