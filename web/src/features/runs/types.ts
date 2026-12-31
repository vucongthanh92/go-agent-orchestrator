import type { Stage } from '../records/states'
import type { Tone } from '../../components/StatusBadge'

// View model for the run screen. Real API records and preview fixtures are both mapped
// to it. An undefined section means "no data", and the screen says so.
export type RunStage = {
  id: Stage
  role: string
  profile: string
  summary: string
  tone: Tone
  label: string
  current?: boolean
  evidence?: { label: string; value: string }[]
  details?: string
}
export type Gate = {
  title: string
  action: string
  tone: Tone
  label: string
  digest?: string
  current?: boolean
  decided?: boolean
}
export type DiffLine = { kind: 'add' | 'remove' | 'context'; text: string }
export type ChangedFile = { path: string; added: number; removed: number; lines: DiffLine[] }
export type LogEvent = {
  at: string
  stage: string
  level: 'info' | 'warning' | 'error'
  message: string
  details?: string
}
export type Check = { command: string; target: string; exit: number; result: string; time: string }

export type RunDetailModel = {
  kind: 'live' | 'preview'
  id: string
  title: string
  tone: Tone
  label: string
  facts: { label: string; value: string; copy?: boolean }[]
  alert?: { tone: 'attention' | 'danger'; title: string; text: string }
  stages: RunStage[]
  gates: Gate[]
  next: string
  plan?: {
    scope: string
    allowed: string[]
    denied: string[]
    acceptance: string[]
    regression: string
  }
  changes?: { files: ChangedFile[]; review: string }
  logs?: LogEvent[]
  checks?: Check[]
  quota?: { used: number; reserved: number; limit: number }
}
