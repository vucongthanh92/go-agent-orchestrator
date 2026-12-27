export const agents = [
  { id: 'codex-primary', name: 'Codex Primary', mode: 'Primary', priority: 100 },
  { id: 'gemini-assistant', name: 'Gemini Assistant', mode: 'Subagent', priority: 50 },
] as const
export const snapshot = '2026-12-26 12:00 UTC'
export const windowLabel = '2026-12-26 00:00 → 2026-12-27 00:00 UTC'
export type UsageEntry = {
  taskId: string
  runId: string
  agentId: string
  input: number
  output: number
}
// Entirely synthetic ledger. All entries belong to the displayed fixed window.
export const ledger: UsageEntry[] = [
  { taskId: 'CR-101', runId: 'mock-cr-101-1', agentId: 'codex-primary', input: 1800, output: 600 },
  { taskId: 'CR-102', runId: 'mock-cr-102-1', agentId: 'codex-primary', input: 3200, output: 1200 },
  {
    taskId: 'CR-102',
    runId: 'mock-cr-102-1',
    agentId: 'gemini-assistant',
    input: 1400,
    output: 400,
  },
  { taskId: 'BL-202', runId: 'mock-bl-202-0', agentId: 'codex-primary', input: 800, output: 200 },
  { taskId: 'BL-202', runId: 'mock-bl-202-1', agentId: 'codex-primary', input: 1700, output: 500 },
  {
    taskId: 'BL-202',
    runId: 'mock-bl-202-1',
    agentId: 'gemini-assistant',
    input: 900,
    output: 300,
  },
  { taskId: 'BL-203', runId: 'mock-bl-203-1', agentId: 'codex-primary', input: 2300, output: 900 },
  {
    taskId: 'BL-203',
    runId: 'mock-bl-203-1',
    agentId: 'gemini-assistant',
    input: 1100,
    output: 300,
  },
  { taskId: 'DC-301', runId: 'mock-dc-301-1', agentId: 'codex-primary', input: 1200, output: 400 },
  {
    taskId: 'DC-301',
    runId: 'mock-dc-301-1',
    agentId: 'gemini-assistant',
    input: 800,
    output: 200,
  },
]
export function totals(entries: UsageEntry[]) {
  const input = entries.reduce((sum, entry) => sum + entry.input, 0)
  const output = entries.reduce((sum, entry) => sum + entry.output, 0)
  return { input, output, total: input + output }
}
export function budget(limit: number, used: number, reserved: number) {
  return {
    remaining: Math.max(0, limit - used - reserved),
    overage: Math.max(0, used + reserved - limit),
  }
}
export function taskBudget(taskId: string) {
  return { limit: 12000, reserved: taskId === 'CR-102' ? 2000 : 0 }
}
export const resetHistory = [
  { at: '2026-12-26 00:00 UTC', reason: 'Scheduled daily budget rollover' },
  { at: '2026-12-25 00:00 UTC', reason: 'Scheduled daily budget rollover' },
]
export function agentBudget(projectId: string, agentId: string) {
  return {
    limit: agentId === 'codex-primary' ? 16000 : 6000,
    reserved: projectId === 'credit' ? (agentId === 'codex-primary' ? 1500 : 500) : 0,
  }
}
export const number = (value: number) => value.toLocaleString('en-US')
