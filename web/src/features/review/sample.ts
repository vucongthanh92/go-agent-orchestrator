import type { Tone } from '../../components/StatusBadge'

// Synthetic. Shows how one external ticket could become several internal tasks.
export type ProposedTask = {
  id: string
  title: string
  acceptance: string
  points: number
  priority: { label: string; tone: Tone }
}
const high = { label: 'High', tone: 'attention' } as const
const medium = { label: 'Medium', tone: 'active' } as const

export const proposal = {
  ticket: 'GitHub #42',
  title: 'Prevent duplicate event credits',
  request:
    'As a credit service owner, I want repeated event deliveries to credit an account exactly once, so balances stay correct.',
  facts: [
    ['Proposed priority', 'High, balance integrity'],
    ['Total estimate', '8 story points'],
    ['Dependencies', 'CR-101 before CR-102'],
    ['Context snapshot', 'ctx-v4 / policy-v3'],
  ],
  tasks: [
    {
      id: 'CR-101',
      title: 'Idempotent credit',
      acceptance: 'Persist the event ID atomically. A replay credits once.',
      points: 5,
      priority: high,
    },
    {
      id: 'CR-102',
      title: 'Regression coverage',
      acceptance: 'Concurrent duplicates pass. The race test is green.',
      points: 2,
      priority: high,
    },
    {
      id: 'CR-103',
      title: 'Document replay policy',
      acceptance: 'Describe duplicate behavior and limits.',
      points: 1,
      priority: medium,
    },
  ] satisfies ProposedTask[],
}
