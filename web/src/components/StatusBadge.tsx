import type { StepState } from '../features/runs/types'
import styles from './Workspace.module.css'

const labels: Record<StepState, string> = {
  'awaiting-review': 'Needs owner review',
  queued: 'Not started',
  locked: 'Waiting for gates',
}
export function StatusBadge({ state }: { state: StepState }) {
  return (
    <span
      className={`${styles.badge} ${state === 'awaiting-review' ? styles.warning : styles.neutral}`}
    >
      {labels[state]}
    </span>
  )
}
