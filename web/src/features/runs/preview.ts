import type { Stage } from '../records/states'
import type { Gate, RunDetailModel, RunStage } from './types'

const roles: Record<Stage, Pick<RunStage, 'role' | 'profile' | 'summary'>> = {
  planner: {
    role: 'Planner',
    profile: 'Codex Primary · priority 100',
    summary:
      'Propose a change to credit.go that counts each unique event ID once. The owner reviews the scope before work continues.',
  },
  'test-author': {
    role: 'Test author',
    profile: 'Gemini Assistant · priority 50',
    summary: 'Describe the frozen acceptance bundle and prove the expected regression on base.',
  },
  developer: {
    role: 'Developer',
    profile: 'Codex Primary · priority 100',
    summary: 'Produce a scoped candidate after plan and test approval.',
  },
  verifier: {
    role: 'Independent executor',
    profile: 'Trusted Go verifier · offline container',
    summary:
      'Run the unchanged Go tests, race tests and vet. Model claims cannot replace actual results.',
  },
  reviewer: {
    role: 'Reviewer',
    profile: 'Gemini Assistant · read-only role',
    summary: 'Review the verified candidate. Publication requires a separate owner decision.',
  },
  'draft-pr': {
    role: 'Draft PR',
    profile: 'Trusted Go publisher · no AI provider',
    summary: 'Create one draft pull request after the owner authorizes the exact candidate.',
  },
}
const locked = { tone: 'neutral', label: 'Waiting for gates' } as const
function stage(id: Stage, state: Pick<RunStage, 'tone' | 'label'> & Partial<RunStage>): RunStage {
  return { id, ...roles[id], ...state }
}

const digests = {
  plan: '4a2f8b1c0d3e5f6a7b8c9d0e1f2a3b4c5d6e7f8091a2b3c4d5e6f70812e90a11',
  tests: '8e3c7a21b4c5d6e7f8091a2b3c4d5e6f708192a3b4c5d6e7f8091a2b3c4ff102',
  candidate: '3b8d1a5566778899aabbccddeeff0011223304ef',
  base: '6b54fd7a1b2c3d4e5f60718293a4b5c6d7e8f901',
}
const plan = {
  scope: 'Decouple counting from delivery. Count each event ID once in credit.go.',
  allowed: ['credit.go', 'credit_test.go'],
  denied: ['.github', 'go.mod'],
  acceptance: ['[E1,E1] credits 100', '[E1,E2] credits 200', 'Empty input credits 0'],
}
const gate = {
  plan: { title: 'Plan approval', action: 'Approve plan' },
  tests: { title: 'Frozen tests', action: 'Approve tests' },
  publish: { title: 'Draft publication', action: 'Authorize publication' },
}

const awaitingPlan: RunDetailModel = {
  kind: 'preview',
  id: 'preview-credit-01',
  title: 'Prevent duplicate event credit',
  tone: 'attention',
  label: 'Plan approval needed',
  facts: [
    { label: 'Repository', value: 'example/credit-fixture' },
    { label: 'Run', value: 'preview-credit-01' },
    { label: 'Attempt', value: '1' },
    { label: 'CI', value: 'not connected' },
  ],
  alert: {
    tone: 'attention',
    title: 'Awaiting plan review — preview only',
    text: 'The sample shows what a governed run will look like. Current versions, digests and lease state must come from the API.',
  },
  stages: [
    stage('planner', { tone: 'attention', label: 'Needs owner review', current: true }),
    stage('test-author', { tone: 'neutral', label: 'Not started' }),
    stage('developer', locked),
    stage('verifier', locked),
    stage('reviewer', locked),
    stage('draft-pr', locked),
  ],
  gates: [
    { ...gate.plan, tone: 'attention', label: 'Awaiting owner review', current: true },
    { ...gate.tests, tone: 'neutral', label: 'Not frozen' },
    { ...gate.publish, tone: 'neutral', label: 'Not authorized' },
  ] satisfies Gate[],
  next: 'Review the proposed scope, then decide on the plan.',
  plan: { ...plan, regression: 'Not run. The test author starts after plan approval.' },
  quota: { used: 2, reserved: 1, limit: 30 },
}

const awaitingPublication: RunDetailModel = {
  kind: 'preview',
  id: 'preview-credit-02',
  title: 'Prevent duplicate event credit, verified candidate',
  tone: 'attention',
  label: 'Ready for draft PR',
  facts: [
    { label: 'Repository', value: 'example/credit-fixture' },
    { label: 'Branch', value: 'main' },
    { label: 'Run', value: 'preview-credit-02' },
    { label: 'Attempt', value: '1' },
    { label: 'Base', value: digests.base, copy: true },
    { label: 'Candidate', value: digests.candidate, copy: true },
  ],
  alert: {
    tone: 'attention',
    title: 'Draft PR authorization needed — preview only',
    text: 'The sample candidate passed its sample checks. Nothing was executed and no pull request exists.',
  },
  stages: [
    stage('planner', {
      tone: 'success',
      label: 'Proposed and approved',
      evidence: [{ label: 'Plan digest', value: digests.plan }],
      details: 'Allowed paths: credit.go, credit_test.go. No dependency change.',
    }),
    stage('test-author', {
      tone: 'active',
      label: 'Frozen',
      evidence: [{ label: 'Test bundle digest', value: digests.tests }],
      details: 'Three acceptance cases. The duplicate case fails on base, as expected.',
    }),
    stage('developer', {
      tone: 'success',
      label: 'Candidate ready',
      evidence: [{ label: 'Candidate', value: digests.candidate }],
      details: 'One changed file, +5 and -1 lines, inside the allowed paths.',
    }),
    stage('verifier', {
      tone: 'success',
      label: 'Passed, verified',
      evidence: [{ label: 'Command', value: 'go test -race ./...' }],
      details: 'Exit code 0. These are executor results, not claims from a model.',
    }),
    stage('reviewer', {
      tone: 'success',
      label: 'No blocking findings',
      details: 'The reviewer read the exact candidate above and cannot change it.',
    }),
    stage('draft-pr', { tone: 'attention', label: 'Needs owner authorization', current: true }),
  ],
  gates: [
    { ...gate.plan, tone: 'success', label: 'Approved', digest: digests.plan, decided: true },
    { ...gate.tests, tone: 'active', label: 'Frozen', digest: digests.tests, decided: true },
    {
      ...gate.publish,
      tone: 'attention',
      label: 'Awaiting owner authorization',
      digest: digests.candidate,
      current: true,
    },
  ],
  next: 'Check the candidate and its evidence, then decide on the draft PR.',
  plan: {
    ...plan,
    regression: 'Expected regression proven on base: [E1,E1] returned 200 instead of 100.',
  },
  changes: {
    files: [
      {
        path: 'credit.go',
        added: 5,
        removed: 1,
        lines: [
          { kind: 'context', text: 'func Total(events []string) int {' },
          { kind: 'remove', text: '\treturn len(events) * 100' },
          { kind: 'add', text: '\tseen := map[string]struct{}{}' },
          { kind: 'add', text: '\tfor _, id := range events {' },
          { kind: 'add', text: '\t\tseen[id] = struct{}{}' },
          { kind: 'add', text: '\t}' },
          { kind: 'add', text: '\treturn len(seen) * 100' },
          { kind: 'context', text: '}' },
        ],
      },
    ],
    review: 'No blocking findings. A changed candidate would invalidate this review.',
  },
  logs: [
    { at: '09:00:02', stage: 'planner', level: 'info', message: 'Plan proposed' },
    { at: '09:04:10', stage: 'planner', level: 'info', message: 'Plan approved by owner' },
    {
      at: '09:06:31',
      stage: 'test-author',
      level: 'warning',
      message: 'Duplicate case failed on base',
      details: 'Expected regression. [E1,E1] returned 200, want 100.',
    },
    { at: '09:08:00', stage: 'test-author', level: 'info', message: 'Test bundle frozen' },
    { at: '09:12:45', stage: 'developer', level: 'info', message: 'Candidate submitted' },
    { at: '09:13:20', stage: 'verifier', level: 'info', message: 'All frozen checks passed' },
    { at: '09:15:02', stage: 'reviewer', level: 'info', message: 'Review finished' },
  ],
  checks: [
    {
      command: 'go test ./...',
      target: 'Base',
      exit: 1,
      result: 'Expected failure',
      time: '1.1 s',
    },
    { command: 'go test ./...', target: 'Candidate', exit: 0, result: 'Passed', time: '1.2 s' },
    {
      command: 'go test -race ./...',
      target: 'Candidate',
      exit: 0,
      result: 'Passed',
      time: '3.4 s',
    },
    { command: 'go vet ./...', target: 'Candidate', exit: 0, result: 'Passed', time: '0.8 s' },
  ],
  quota: { used: 5, reserved: 0, limit: 30 },
}

export const previewRun = awaitingPlan
export const previewRuns = [awaitingPlan, awaitingPublication]

export async function getPreviewRun(id: string): Promise<RunDetailModel> {
  // A replaceable, asynchronous fixture boundary; this makes zero HTTP requests.
  const run = previewRuns.find((item) => item.id === id)
  if (!run) throw new Error('Preview run not found')
  return run
}
