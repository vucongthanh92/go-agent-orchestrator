import type { PreviewRun } from './types'

export const previewRun: PreviewRun = {
  id: 'preview-credit-01',
  title: 'Prevent duplicate event credit',
  repository: 'example/credit-fixture',
  quota: { used: 2, reserved: 1, limit: 30 },
  steps: [
    {
      id: 'planner',
      role: 'Planner',
      profile: 'Codex Primary · priority 100',
      summary:
        'Propose a change to credit.go that counts each unique event ID once. The owner reviews the scope before work continues.',
      state: 'awaiting-review',
    },
    {
      id: 'test-author',
      role: 'Test author',
      profile: 'Gemini Assistant · priority 50',
      summary: 'Describe the frozen acceptance bundle and prove the expected regression on base.',
      state: 'queued',
    },
    {
      id: 'developer',
      role: 'Developer',
      profile: 'Codex Primary · priority 100',
      summary: 'Produce a scoped candidate after plan and test approval.',
      state: 'locked',
    },
    {
      id: 'executor',
      role: 'Independent executor',
      profile: 'Trusted Go verifier · offline container',
      summary:
        'Run the unchanged Go tests, race tests and vet. Model claims cannot replace actual results.',
      state: 'locked',
    },
    {
      id: 'reviewer',
      role: 'Reviewer',
      profile: 'Gemini Assistant · read-only role',
      summary: 'Review the verified candidate. Publication requires a separate owner decision.',
      state: 'locked',
    },
  ],
}

export async function getPreviewRun(id: string): Promise<PreviewRun> {
  // A replaceable, asynchronous fixture boundary; this makes zero HTTP requests.
  if (id !== previewRun.id) throw new Error('Preview run not found')
  return previewRun
}
