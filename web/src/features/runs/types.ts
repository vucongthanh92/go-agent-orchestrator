// A synthetic UI view model, deliberately separate from the Go API DTOs.
export type StepState = 'awaiting-review' | 'queued' | 'locked'
export interface PreviewStep {
  readonly id: string
  readonly role: string
  readonly profile: string
  readonly summary: string
  readonly state: StepState
}
export interface PreviewRun {
  readonly id: string
  readonly title: string
  readonly repository: string
  readonly steps: readonly PreviewStep[]
  readonly quota: { readonly used: number; readonly reserved: number; readonly limit: number }
}
