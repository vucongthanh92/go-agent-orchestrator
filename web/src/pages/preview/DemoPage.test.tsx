import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { expect, it, vi } from 'vitest'
import { DemoPage } from './DemoPage'

it('requires separate mock gate confirmations and completes without network requests', async () => {
  const fetch = vi.spyOn(globalThis, 'fetch')
  const user = userEvent.setup()
  render(<DemoPage />)
  await user.click(screen.getByRole('button', { name: 'Create demo task' }))
  expect(screen.getByRole('button', { name: 'Simulate plan approval' })).toBeDisabled()
  await user.click(screen.getByRole('checkbox'))
  await user.click(screen.getByRole('button', { name: 'Simulate plan approval' }))
  expect(screen.getByRole('button', { name: 'Simulate test approval' })).toBeDisabled()
  await user.click(screen.getByRole('checkbox'))
  for (const name of [
    'Simulate test approval',
    'Simulate implementation',
    'Simulate verification',
    'Simulate review',
  ]) {
    await user.click(screen.getByRole('button', { name }))
  }
  expect(screen.getByRole('button', { name: 'Simulate draft publication' })).toBeDisabled()
  await user.click(screen.getByRole('checkbox'))
  await user.click(screen.getByRole('button', { name: 'Simulate draft publication' }))
  expect(screen.getByRole('heading', { name: 'Draft PR · simulated' })).toBeVisible()
  expect(screen.queryByRole('button', { name: 'Cancel demo run' })).not.toBeInTheDocument()
  expect(fetch).not.toHaveBeenCalled()
  await user.click(screen.getByRole('button', { name: 'Reset demo' }))
  expect(screen.getByRole('button', { name: 'Create demo task' })).toBeVisible()
})

it('validates blank input and closes a cancelled demo without claiming a runtime stop', async () => {
  const user = userEvent.setup()
  render(<DemoPage />)
  await user.clear(screen.getByLabelText('Task title'))
  expect(screen.getByRole('button', { name: 'Create demo task' })).toBeDisabled()
  await user.type(screen.getByLabelText('Task title'), 'Cancellation fixture')
  await user.click(screen.getByRole('button', { name: 'Create demo task' }))
  await user.click(screen.getByRole('button', { name: 'Cancel demo run' }))
  expect(screen.getByRole('heading', { name: 'Demo cancelled' })).toBeVisible()
  expect(screen.getByText(/No runtime existed/)).toBeVisible()
  expect(screen.queryByRole('checkbox')).not.toBeInTheDocument()
})
