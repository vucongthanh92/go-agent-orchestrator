import type { Tone } from '../../components/StatusBadge'

export const stages = [
  'planner',
  'test-author',
  'developer',
  'verifier',
  'reviewer',
  'draft-pr',
] as const
export type Stage = (typeof stages)[number]
export const stageNames: Record<Stage, string> = {
  planner: 'Planner',
  'test-author': 'Test author',
  developer: 'Developer',
  verifier: 'Independent verifier',
  reviewer: 'Reviewer',
  'draft-pr': 'Draft PR',
}
export type Group = 'attention' | 'running' | 'queued' | 'completed' | 'closed' | 'unknown'

export type RunRecord = {
  run_id: string
  state: string
  state_version?: number
  base_sha?: string
  candidate_sha?: string | null
  plan_digest?: string | null
  tests_digest?: string | null
  policy_digest?: string
  stop_reason: string | null
  execution?: string
  cancel_requested_at?: string | null
}
export type TaskRecord = { id: string; created_at: string; runs: RunRecord[] }

export type RunView = { label: string; tone: Tone; group: Group; next: string; stage?: Stage }

const wait = 'No action needed'
// Mirrors the CHECK constraint on runs.state in migrations/000001_orchestration.up.sql.
const known: Record<string, RunView> = {
  QUEUED: { label: 'Queued', tone: 'neutral', group: 'queued', next: 'Waiting for a worker' },
  PLANNING: { label: 'Planning', tone: 'active', group: 'running', next: wait, stage: 'planner' },
  WAITING_PLAN_APPROVAL: {
    label: 'Plan approval needed',
    tone: 'attention',
    group: 'attention',
    next: 'Review and approve the plan',
    stage: 'planner',
  },
  TEST_DESIGN: {
    label: 'Writing tests',
    tone: 'active',
    group: 'running',
    next: wait,
    stage: 'test-author',
  },
  WAITING_TEST_APPROVAL: {
    label: 'Test approval needed',
    tone: 'attention',
    group: 'attention',
    next: 'Review and freeze the tests',
    stage: 'test-author',
  },
  IMPLEMENTING: {
    label: 'Implementing',
    tone: 'active',
    group: 'running',
    next: wait,
    stage: 'developer',
  },
  VERIFYING: {
    label: 'Verifying',
    tone: 'active',
    group: 'running',
    next: wait,
    stage: 'verifier',
  },
  REVIEWING: {
    label: 'Reviewing',
    tone: 'active',
    group: 'running',
    next: wait,
    stage: 'reviewer',
  },
  // Also the state right after test approval, before a worker picks the run up again.
  RETRYING: {
    label: 'Queued to continue',
    tone: 'neutral',
    group: 'queued',
    next: 'Waiting for a worker',
  },
  READY_FOR_PR: {
    label: 'Ready for draft PR',
    tone: 'attention',
    group: 'attention',
    next: 'Authorize the draft PR',
    stage: 'draft-pr',
  },
  PUBLISHING: {
    label: 'Publishing draft PR',
    tone: 'active',
    group: 'running',
    next: wait,
    stage: 'draft-pr',
  },
  PR_CREATED: {
    label: 'Draft PR created',
    tone: 'success',
    group: 'completed',
    next: 'Review the draft PR on GitHub',
  },
  HUMAN_REVIEW: {
    label: 'Human review',
    tone: 'attention',
    group: 'attention',
    next: 'Review the draft PR on GitHub',
  },
  MERGED: { label: 'Merged', tone: 'success', group: 'completed', next: 'None' },
  NEEDS_HUMAN: {
    label: 'Needs your decision',
    tone: 'attention',
    group: 'attention',
    next: 'Read the stop reason',
  },
  CANCELLED: { label: 'Cancelled', tone: 'neutral', group: 'closed', next: 'None' },
  FAILED: { label: 'Failed', tone: 'danger', group: 'closed', next: 'Read the stop reason' },
}

export const stopUncertain = (run: RunRecord) => run.stop_reason === 'TERMINATION_UNCONFIRMED'

export function runView(run: RunRecord): RunView {
  const base = known[run.state]
  if (!base) {
    return { label: run.state, tone: 'neutral', group: 'unknown', next: 'Unknown state' }
  }
  if (run.state === 'NEEDS_HUMAN' && stopUncertain(run)) {
    return {
      ...base,
      label: 'Stop uncertain, quarantined',
      tone: 'danger',
      next: 'Confirm the runtime stopped',
    }
  }
  // A cancel request is not a confirmed stop. Only the CANCELLED state is.
  if (run.cancel_requested_at && (base.group === 'running' || base.group === 'queued')) {
    return {
      ...base,
      label: 'Cancel requested',
      tone: 'attention',
      next: 'Waiting for a confirmed stop',
    }
  }
  return base
}

export const isPublished = (run: RunRecord) =>
  ['PR_CREATED', 'HUMAN_REVIEW', 'MERGED'].includes(run.state)

// Counts finished workflow stages. A stopped run does not say how far it got, so its
// progress is unknown, not zero.
export function runProgress(run: RunRecord): { step: string; done?: number } {
  if (isPublished(run)) return { step: 'Finished', done: stages.length }
  if (run.state === 'QUEUED') return { step: 'Not started', done: 0 }
  const { stage } = runView(run)
  if (!stage) return { step: 'Unavailable' }
  return { step: stageNames[stage], done: stages.indexOf(stage) }
}

// The API returns runs oldest first, so the last one is the current attempt.
export function latestRun(task: TaskRecord): RunRecord | undefined {
  return task.runs[task.runs.length - 1]
}

export const groups: { id: Group | 'all'; label: string }[] = [
  { id: 'all', label: 'All' },
  { id: 'attention', label: 'Needs attention' },
  { id: 'running', label: 'Running' },
  { id: 'queued', label: 'Queued' },
  { id: 'completed', label: 'Completed' },
  { id: 'closed', label: 'Failed or cancelled' },
]
