import type { PreviewStep } from '../features/runs/types'
import { StatusBadge } from './StatusBadge'
import styles from './Workspace.module.css'

export function PipelineStep({ step, order }: { step: PreviewStep; order: number }) {
  return (
    <li className={styles.step}>
      <span className={styles.stepNumber} aria-hidden="true">
        {String(order).padStart(2, '0')}
      </span>
      <article className={styles.stepCard} aria-labelledby={`step-${step.id}`}>
        <div className={styles.stepTop}>
          <h3 id={`step-${step.id}`}>{step.role}</h3>
          <StatusBadge state={step.state} />
        </div>
        <p className={styles.profile}>{step.profile}</p>
        <p>{step.summary}</p>
      </article>
    </li>
  )
}
