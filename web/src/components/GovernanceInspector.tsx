import { useId, useState } from 'react'
import { Icon } from './Icon'
import styles from './Workspace.module.css'

const gates = [
  { title: 'Plan approval', state: 'Awaiting owner review', action: 'Approve plan' },
  { title: 'Frozen tests', state: 'Not frozen', action: 'Approve tests' },
  { title: 'Draft publication', state: 'Not authorized', action: 'Authorize publication' },
]
export function GovernanceInspector() {
  const [explanationOpen, setExplanationOpen] = useState(false)
  const explanationId = useId()
  return (
    <aside className={styles.inspector} aria-label="Governance inspector">
      <p className={styles.eyebrow}>Governance inspector</p>
      <h2>
        Human decisions,
        <br />
        explicitly recorded.
      </h2>
      <p className={styles.muted}>Illustrative gate states. No approval has been recorded.</p>
      <ol className={styles.gates}>
        {gates.map((gate, index) => (
          <li key={gate.title} className={styles.gate}>
            <span className={styles.gateIndex}>Gate {index + 1}</span>
            <h3>{gate.title}</h3>
            <p>{gate.state}</p>
            <button className={styles.disabledAction} type="button" disabled>
              {gate.action}
            </button>
          </li>
        ))}
      </ol>
      <button
        className={styles.textButton}
        type="button"
        aria-expanded={explanationOpen}
        aria-controls={explanationId}
        onClick={() => setExplanationOpen((open) => !open)}
      >
        Why are actions unavailable?
      </button>
      <p id={explanationId} hidden={!explanationOpen} className={styles.explanation}>
        This is a read-only preview. Authenticated API integration comes next. Only the Go API can
        validate current versions, digests and owner authority.
      </p>
      <div className={styles.boundary}>
        <Icon name="lock" />
        <div>
          <strong>Lease &amp; fence telemetry</strong>
          <p>Not loaded. The browser never invents a heartbeat or releases a quarantined run.</p>
        </div>
      </div>
    </aside>
  )
}
