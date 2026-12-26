export const members = [
  { id: 'an', name: 'An Nguyen' },
  { id: 'binh', name: 'Binh Tran' },
  { id: 'chi', name: 'Chi Le' },
] as const
export const projects = [
  {
    id: 'credit',
    name: 'Credit Engine',
    organization: 'Acme Studio',
    repository: 'example/credit-engine',
    members: { an: 'Lead', binh: 'Developer' },
  },
  {
    id: 'billing',
    name: 'Billing Portal',
    organization: 'Acme Studio',
    repository: 'example/billing-portal',
    members: { an: 'Developer', chi: 'Lead' },
  },
  {
    id: 'docs',
    name: 'Developer Docs',
    organization: 'Northwind Lab',
    repository: 'example/developer-docs',
    members: { binh: 'Lead', chi: 'Viewer' },
  },
] satisfies Project[]
export type Project = {
  id: string
  name: string
  organization: string
  repository: string
  members: Partial<Record<string, string>>
}
export const statuses = [
  'Queued',
  'Awaiting approval',
  'In progress',
  'Needs attention',
  'Draft ready',
] as const
export type TaskStatus = (typeof statuses)[number]
export type MockTask = {
  id: string
  projectId: string
  title: string
  description: string
  requester: string
  assignee: string
  approver: string
  priority: 'High' | 'Normal'
  status: TaskStatus
  acceptance: string[]
  runs: { id: string; state: string; note: string }[]
}
export const tasks: MockTask[] = [
  {
    id: 'CR-101',
    projectId: 'credit',
    title: 'Prevent duplicate event credits',
    description: 'Count each event ID once, including repeated deliveries. Scope: credit.go only.',
    requester: 'binh',
    assignee: 'an',
    approver: 'an',
    priority: 'High',
    status: 'Awaiting approval',
    acceptance: ['[E1,E1] credits 100', '[E1,E2] credits 200', 'Empty input credits 0'],
    runs: [
      {
        id: 'mock-cr-101-1',
        state: 'WAITING_PLAN_APPROVAL',
        note: 'Synthetic planner proposal awaits An. No model was called.',
      },
    ],
  },
  {
    id: 'CR-102',
    projectId: 'credit',
    title: 'Validate negative credit amounts',
    description: 'Reject negative values before recording a credit.',
    requester: 'an',
    assignee: 'binh',
    approver: 'an',
    priority: 'Normal',
    status: 'In progress',
    acceptance: ['Negative input returns a validation error'],
    runs: [
      {
        id: 'mock-cr-102-1',
        state: 'IMPLEMENTING',
        note: 'Illustrative implementation state; no process is running.',
      },
    ],
  },
  {
    id: 'CR-103',
    projectId: 'credit',
    title: 'Document event replay policy',
    description: 'Explain replay handling with synthetic examples.',
    requester: 'an',
    assignee: 'binh',
    approver: 'an',
    priority: 'Normal',
    status: 'Queued',
    acceptance: ['Include replay and duplicate examples'],
    runs: [],
  },
  {
    id: 'BL-201',
    projectId: 'billing',
    title: 'Clarify invoice totals',
    description: 'Show a clear subtotal and tax breakdown on the sample invoice.',
    requester: 'chi',
    assignee: 'an',
    approver: 'chi',
    priority: 'Normal',
    status: 'Queued',
    acceptance: ['Subtotal plus tax equals total'],
    runs: [],
  },
  {
    id: 'BL-202',
    projectId: 'billing',
    title: 'Resolve rounding discrepancy',
    description: 'Investigate conflicting expectations before implementation.',
    requester: 'an',
    assignee: 'chi',
    approver: 'chi',
    priority: 'High',
    status: 'Needs attention',
    acceptance: ['Owner confirms rounding policy'],
    runs: [
      {
        id: 'mock-bl-202-1',
        state: 'NEEDS_HUMAN',
        note: 'Synthetic stop: rounding policy needs clarification.',
      },
      {
        id: 'mock-bl-202-0',
        state: 'CANCELLED',
        note: 'Previous illustrative attempt; not actual teardown evidence.',
      },
    ],
  },
  {
    id: 'BL-203',
    projectId: 'billing',
    title: 'Improve empty invoice message',
    description: 'Provide an actionable empty state for new users.',
    requester: 'chi',
    assignee: 'an',
    approver: 'chi',
    priority: 'Normal',
    status: 'Draft ready',
    acceptance: ['Explain how to add the first invoice'],
    runs: [
      {
        id: 'mock-bl-203-1',
        state: 'PR_CREATED',
        note: 'Synthetic draft state. No GitHub PR or URL exists.',
      },
    ],
  },
  {
    id: 'DC-301',
    projectId: 'docs',
    title: 'Explain local setup',
    description: 'Describe loopback-only startup using a fixture.',
    requester: 'chi',
    assignee: 'binh',
    approver: 'binh',
    priority: 'Normal',
    status: 'Awaiting approval',
    acceptance: ['Document the local startup command'],
    runs: [
      {
        id: 'mock-dc-301-1',
        state: 'WAITING_TEST_APPROVAL',
        note: 'Illustrative acceptance bundle awaits Binh.',
      },
    ],
  },
  {
    id: 'DC-302',
    projectId: 'docs',
    title: 'Review glossary terminology',
    description: 'Collect feedback on task, run and step definitions.',
    requester: 'chi',
    assignee: 'binh',
    approver: 'binh',
    priority: 'Normal',
    status: 'Queued',
    acceptance: ['Keep human roles separate from agent roles'],
    runs: [],
  },
]
export function memberName(id: string) {
  return members.find((member) => member.id === id)?.name ?? 'Unknown member'
}
export function permittedProjects(userId: string): Project[] {
  return projects.filter((project) => userId in project.members)
}
