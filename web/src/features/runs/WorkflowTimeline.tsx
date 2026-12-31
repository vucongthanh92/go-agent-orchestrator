import { CopyValue } from '../../components/CopyValue'
import { StatusBadge } from '../../components/StatusBadge'
import type { RunStage } from './types'
import styles from './Run.module.css'
import ui from '../../components/ui.module.css'

const isCode = /^[a-f0-9]{40,64}$/

export function WorkflowTimeline({ stages }: { stages: RunStage[] }) {
  return (
    <ol className={styles.timeline}>
      {stages.map((stage, index) => (
        <li
          key={stage.id}
          className={`${styles.step} ${stage.current ? styles.current : ''}`}
          aria-current={stage.current ? 'step' : undefined}
        >
          <span className={`${styles.stepNumber} ${ui[stage.tone]}`} aria-hidden="true">
            {index + 1}
          </span>
          <article aria-labelledby={`step-${stage.id}`}>
            <div className={styles.stepTop}>
              <h3 id={`step-${stage.id}`}>{stage.role}</h3>
              <StatusBadge tone={stage.tone} label={stage.label} />
            </div>
            <p className={styles.profile}>{stage.profile}</p>
            <p>{stage.summary}</p>
            {stage.evidence?.map((row) => (
              <p key={row.label}>
                {row.label}:{' '}
                {isCode.test(row.value) ? (
                  <CopyValue value={row.value} label={row.label.toLowerCase()} />
                ) : (
                  <code className={ui.chip}>{row.value}</code>
                )}
              </p>
            ))}
            {stage.details && (
              <details>
                <summary>Details for {stage.role.toLowerCase()}</summary>
                <p>{stage.details}</p>
              </details>
            )}
          </article>
        </li>
      ))}
    </ol>
  )
}
