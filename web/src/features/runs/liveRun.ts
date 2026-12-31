import {
  runView,
  stages,
  stopUncertain,
  type RunRecord,
  type Stage,
  type TaskRecord,
} from '../records/states'
import type { Gate, RunDetailModel, RunStage } from './types'

const roles: Record<Stage, [role: string, summary: string]> = {
  planner: ['Planner', 'Proposes the scope, allowed paths and acceptance criteria.'],
  'test-author': ['Test author', 'Writes acceptance checks and proves the regression on base.'],
  developer: ['Developer', 'Changes code only inside the approved scope.'],
  verifier: ['Independent verifier', 'Trusted Go code runs the frozen checks. No AI provider.'],
  reviewer: ['Reviewer', 'Reads the exact verified candidate. Cannot change it.'],
  'draft-pr': ['Draft PR', 'The trusted Go publisher creates one draft pull request.'],
}
const published = ['PR_CREATED', 'HUMAN_REVIEW', 'MERGED']

// Only the current state says which stage a run is in. A stopped run does not tell the
// browser how far it got, so its stages stay "Unavailable" instead of a guess.
function liveStages(run: RunRecord): RunStage[] {
  const view = runView(run)
  const current = view.stage ? stages.indexOf(view.stage) : -1
  return stages.map((id, index) => {
    const [role, summary] = roles[id]
    const base = { id, role, summary, profile: 'Provider and model unavailable' }
    if (id === 'verifier') base.profile = 'Deterministic Go verifier'
    if (id === 'draft-pr') base.profile = 'Trusted Go publisher'
    if (published.includes(run.state)) return { ...base, tone: 'success', label: 'Finished' }
    if (run.state === 'QUEUED') return { ...base, tone: 'neutral', label: 'Not started' }
    if (current < 0) return { ...base, tone: 'neutral', label: 'Unavailable' }
    if (index < current) return { ...base, tone: 'success', label: 'Finished' }
    if (index > current) return { ...base, tone: 'neutral', label: 'Waiting' }
    return { ...base, tone: view.tone, label: view.label, current: true }
  })
}

function liveGates(run: RunRecord): Gate[] {
  const past = (stage: Stage) => {
    const now = runView(run).stage
    return (
      published.includes(run.state) ||
      (now !== undefined && stages.indexOf(now) > stages.indexOf(stage))
    )
  }
  // A digest alone proves that evidence exists, not that the owner approved it.
  function gate(
    title: string,
    action: string,
    waiting: string,
    done: boolean,
    digest?: string | null,
  ): Gate {
    const base = { title, action, digest: digest ?? undefined }
    if (run.state === waiting)
      return { ...base, tone: 'attention', label: 'Waiting for your decision', current: true }
    if (done) return { ...base, tone: 'success', label: 'Approved', decided: true }
    return { ...base, tone: 'neutral', label: digest ? 'Status unavailable' : 'Not reached' }
  }
  const authorized = run.state === 'PUBLISHING' || published.includes(run.state)
  return [
    gate(
      'Plan approval',
      'Approve plan',
      'WAITING_PLAN_APPROVAL',
      past('planner'),
      run.plan_digest,
    ),
    gate(
      'Frozen tests',
      'Approve tests',
      'WAITING_TEST_APPROVAL',
      past('test-author'),
      run.tests_digest,
    ),
    gate(
      'Draft publication',
      'Authorize publication',
      'READY_FOR_PR',
      authorized,
      run.candidate_sha,
    ),
  ]
}

function alert(run: RunRecord): RunDetailModel['alert'] {
  if (stopUncertain(run))
    return {
      tone: 'danger',
      title: 'Stop uncertain, run quarantined',
      text: 'The runtime was not confirmed stopped. Do not start a replacement attempt until it is.',
    }
  if (run.state === 'CANCELLED') return undefined
  if (run.cancel_requested_at)
    return {
      tone: 'attention',
      title: 'Cancel requested',
      text: 'The stop is not confirmed yet, so this run is not cancelled.',
    }
  if (run.stop_reason)
    return {
      tone: run.state === 'FAILED' ? 'danger' : 'attention',
      title: 'Run stopped',
      text: `Reason from the server: ${run.stop_reason}`,
    }
  return undefined
}

export function toRunDetail(
  task: TaskRecord,
  run: RunRecord,
  context: { title?: string; repository?: string; branch?: string },
): RunDetailModel {
  const view = runView(run)
  const facts: RunDetailModel['facts'] = [
    { label: 'Repository', value: context.repository ?? 'Unavailable' },
    { label: 'Branch', value: context.branch ?? 'Unavailable' },
    { label: 'Run', value: run.run_id, copy: true },
    { label: 'Attempt', value: `${task.runs.indexOf(run) + 1} of ${task.runs.length}` },
    { label: 'State', value: run.state },
    { label: 'Mode', value: run.execution ?? 'Unavailable' },
    { label: 'Elapsed', value: 'Unavailable' },
  ]
  if (run.base_sha) facts.push({ label: 'Base', value: run.base_sha, copy: true })
  if (run.candidate_sha) facts.push({ label: 'Candidate', value: run.candidate_sha, copy: true })
  if (run.policy_digest) facts.push({ label: 'Policy', value: run.policy_digest, copy: true })
  return {
    kind: 'live',
    id: run.run_id,
    title: context.title ?? `Run ${run.run_id}`,
    tone: view.tone,
    label: view.label,
    facts,
    alert: alert(run),
    stages: liveStages(run),
    gates: liveGates(run),
    next: view.next,
  }
}
