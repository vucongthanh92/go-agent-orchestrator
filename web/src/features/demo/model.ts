export const stages = [
  'Plan approval',
  'Test approval',
  'Implementation',
  'Independent verification',
  'Review',
  'Publication approval',
  'Draft PR preview',
] as const

export const actions = [
  'Simulate plan approval',
  'Simulate test approval',
  'Simulate implementation',
  'Simulate verification',
  'Simulate review',
  'Simulate draft publication',
] as const

export type DemoRun = {
  title: string
  project: string
  stage: number
  cancelled: boolean
  events: string[]
}
export type DemoAction =
  | { type: 'create'; title: string; project: string }
  | { type: 'advance' }
  | { type: 'cancel' }
  | { type: 'reset' }

export function demoReducer(run: DemoRun | null, action: DemoAction): DemoRun | null {
  if (action.type === 'reset') return null
  if (action.type === 'create') {
    if (run || !action.title.trim() || action.title.trim().length > 120) return run
    return {
      title: action.title.trim(),
      project: action.project,
      stage: 0,
      cancelled: false,
      events: ['Demo task created. Synthetic planner proposal is ready.'],
    }
  }
  if (!run || run.cancelled || run.stage === stages.length - 1) return run
  if (action.type === 'cancel') {
    return {
      ...run,
      cancelled: true,
      events: [...run.events, 'Demo cancelled. No runtime existed or needed stopping.'],
    }
  }
  return {
    ...run,
    stage: run.stage + 1,
    events: [...run.events, `${actions[run.stage]} completed locally.`],
  }
}
