import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter } from 'react-router'
import { expect, it, vi } from 'vitest'
import { LoginPage } from '../../pages/LoginPage'
import { CreateResource } from './CreateResource'
import { RepositoryLink } from './RepositoryLink'

it('keeps OAuth setup unavailable when the local provider is not configured', async () => {
  vi.spyOn(globalThis, 'fetch').mockResolvedValue(new Response('{}', { status: 404 }))
  render(
    <MemoryRouter>
      <LoginPage />
    </MemoryRouter>,
  )
  await screen.findByRole('alert')
  expect(screen.getByRole('button', { name: 'Sign in with GitHub' })).toBeDisabled()
  expect(screen.queryByLabelText('First-owner setup code')).not.toBeInTheDocument()
})

it('clears first-owner setup input and rejects an unexpected authorization destination', async () => {
  const writes: RequestInit[] = []
  vi.spyOn(globalThis, 'fetch').mockImplementation(async (_input, init) => {
    if (init?.method === 'POST') {
      writes.push(init)
      return new Response(JSON.stringify({ authorize_url: 'https://evil.invalid/login' }))
    }
    return new Response(JSON.stringify({ configured: true, setup_required: true, session: null }))
  })
  render(
    <MemoryRouter>
      <LoginPage />
    </MemoryRouter>,
  )
  const user = userEvent.setup()
  const code = await screen.findByLabelText('First-owner setup code')
  await user.type(code, 'a'.repeat(48))
  await user.click(screen.getByRole('button', { name: 'Sign in with GitHub' }))
  await screen.findByRole('alert')
  expect(code).toHaveValue('')
  expect(writes).toHaveLength(1)
  expect(new Headers(writes[0].headers).has('Authorization')).toBe(false)
  expect(localStorage.length + sessionStorage.length).toBe(0)
})

it('retries an uncertain organization creation with the same key and frozen input', async () => {
  const writes: RequestInit[] = []
  vi.spyOn(globalThis, 'fetch').mockImplementation(async (_input, init) => {
    writes.push(init!)
    return new Response(JSON.stringify(writes.length === 1 ? {} : { id: 'org-1' }), {
      status: writes.length === 1 ? 503 : 200,
    })
  })
  const completed = vi.fn().mockResolvedValue(undefined)
  render(
    <CreateResource
      title="Create organization"
      path="onboarding/organizations"
      csrf="synthetic-csrf"
      onCreated={completed}
    />,
  )
  const user = userEvent.setup()
  await user.type(screen.getByLabelText('Organization name'), 'Local studio')
  await user.click(screen.getByRole('button', { name: 'Create organization' }))
  await screen.findByRole('alert')
  expect(screen.getByLabelText('Organization name')).toHaveAttribute('readonly')
  await user.click(screen.getByRole('button', { name: 'Retry same request' }))
  await waitFor(() => expect(completed).toHaveBeenCalledWith('org-1'))
  expect(writes).toHaveLength(2)
  expect(writes[0].body).toBe(writes[1].body)
  expect(new Headers(writes[0].headers).get('Idempotency-Key')).toBe(
    new Headers(writes[1].headers).get('Idempotency-Key'),
  )
  expect(new Headers(writes[0].headers).get('X-CSRF-Token')).toBe('synthetic-csrf')
})

it('requires repository confirmation and freezes the selected ID after an uncertain link', async () => {
  const writes: RequestInit[] = []
  vi.spyOn(globalThis, 'fetch').mockImplementation(async (_input, init) => {
    if (init?.method === 'POST') {
      writes.push(init)
      return new Response('{}', { status: 503 })
    }
    return new Response(
      JSON.stringify({ repositories: [{ id: 7, full_name: 'fixture/public' }], has_more: false }),
    )
  })
  render(
    <MemoryRouter>
      <RepositoryLink
        csrf="synthetic-csrf"
        project={{
          id: 'project-1',
          org_id: 'org-1',
          name: 'Project',
          name_version: 0,
          archived_at: null,
          lifecycle_version: 0,
          repository: '',
          repository_id: null,
          enabled: false,
        }}
        onLinked={vi.fn()}
      />
    </MemoryRouter>,
  )
  const user = userEvent.setup()
  const select = screen.getByRole('combobox', { name: 'Public repository' })
  await waitFor(() => expect(select).toBeEnabled())
  await user.selectOptions(select, '7')
  expect(screen.getByRole('button', { name: 'Link repository' })).toBeDisabled()
  await user.click(screen.getByRole('checkbox', { name: /^I confirm this repository/ }))
  await user.click(screen.getByRole('button', { name: 'Link repository' }))
  await screen.findByRole('alert')
  expect(select).toBeDisabled()
  await user.click(screen.getByRole('button', { name: 'Retry same repository link' }))
  await waitFor(() => expect(writes).toHaveLength(2))
  expect(writes[0].body).toBe(writes[1].body)
  expect(new Headers(writes[0].headers).get('Idempotency-Key')).toBe(
    new Headers(writes[1].headers).get('Idempotency-Key'),
  )
})

it('allows reconnecting GitHub while an owner session remains active', async () => {
  vi.spyOn(globalThis, 'fetch').mockResolvedValue(
    new Response(
      JSON.stringify({
        configured: true,
        setup_required: false,
        session: { display_name: 'Existing owner' },
      }),
    ),
  )
  render(
    <MemoryRouter>
      <LoginPage />
    </MemoryRouter>,
  )
  await screen.findByRole('heading', { name: 'Reconnect GitHub' })
  expect(screen.getByRole('button', { name: 'Sign in with GitHub' })).toBeEnabled()
  expect(screen.queryByLabelText('First-owner setup code')).not.toBeInTheDocument()
})

it('links a repository through a read app using only the selected IDs', async () => {
  const writes: RequestInit[] = []
  vi.spyOn(globalThis, 'fetch').mockImplementation(async (_, init) => {
    if (init?.method === 'POST') {
      writes.push(init)
      return new Response('{"id":"project-1"}')
    }
    return new Response('{"repositories":[],"has_more":false}')
  })
  const onLinked = vi.fn().mockResolvedValue(undefined)
  render(
    <MemoryRouter>
      <RepositoryLink
        csrf="synthetic-csrf"
        project={{
          id: 'project-1',
          org_id: 'org-1',
          name: 'Project',
          name_version: 0,
          archived_at: null,
          lifecycle_version: 0,
          repository: '',
          repository_id: null,
          enabled: false,
        }}
        onLinked={onLinked}
      />
    </MemoryRouter>,
  )
  const user = userEvent.setup()
  const readApp = screen.getByRole('checkbox', { name: 'Use a configured GitHub read app' })
  await waitFor(() => expect(readApp).toBeEnabled())
  await user.click(readApp)
  await user.type(screen.getByRole('textbox', { name: 'GitHub repository ID' }), '702')
  const submit = screen.getByRole('button', { name: 'Link repository' })
  expect(submit).toBeDisabled()
  await user.type(screen.getByRole('textbox', { name: 'GitHub App installation ID' }), '91')
  await user.click(screen.getByRole('checkbox', { name: /^I confirm this repository/ }))
  await user.click(submit)
  await waitFor(() => expect(onLinked).toHaveBeenCalledOnce())
  expect(writes).toHaveLength(1)
  expect(JSON.parse(String(writes[0].body))).toEqual({
    project_id: 'project-1',
    repository_id: 702,
    read_installation_id: 91,
  })
})
