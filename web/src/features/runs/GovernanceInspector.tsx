import { useId, useState } from 'react'
import { CopyValue } from '../../components/CopyValue'
import { Icon } from '../../components/Icon'
import { StatusBadge } from '../../components/StatusBadge'
import type { Gate, RunDetailModel } from './types'
import styles from './Run.module.css'
import ui from '../../components/ui.module.css'

type Props = { kind: RunDetailModel['kind']; gates: Gate[]; next: string; needsHuman: boolean }

export function GovernanceInspector({ kind, gates, next, needsHuman }: Props) {
  const [explanationOpen, setExplanationOpen] = useState(false)
  const explanationId = useId()
  return (
    <aside className={styles.inspector} aria-label="Governance inspector">
      {needsHuman && (
        <section className={ui.card}>
          <h2>Your decision</h2>
          <p>
            Nothing restarts or changes provider on its own. A replacement attempt needs a
            server-confirmed stop first.
          </p>
          <div className={ui.actions}>
            <button disabled>Retry</button>
            <button disabled>Reassign provider</button>
            <button disabled>Cancel run</button>
          </div>
          <p className={ui.small}>These actions have no browser API yet.</p>
        </section>
      )}
      <section className={ui.card}>
        <h2>{needsHuman ? 'Approval gates' : 'Your decision'}</h2>
        <p className={styles.next}>{next}</p>
        {kind === 'preview' && <p>Illustrative gate states. No approval has been recorded.</p>}
        <ol className={styles.gates}>
          {gates.map((gate, index) => (
            <li key={gate.title}>
              <span className={styles.gateIndex} aria-hidden="true">
                {index + 1}
              </span>
              <div>
                <h3>{gate.title}</h3>
                <StatusBadge tone={gate.tone} label={gate.label} />
                {gate.digest && (
                  <CopyValue value={gate.digest} label={`${gate.title.toLowerCase()} evidence`} />
                )}
                {!gate.decided && (
                  <button
                    className={
                      gate.current ? `${ui.primary} ${styles.gateAction}` : styles.gateAction
                    }
                    type="button"
                    disabled
                  >
                    {gate.action}
                  </button>
                )}
              </div>
            </li>
          ))}
        </ol>
        <button
          className={ui.link}
          type="button"
          aria-expanded={explanationOpen}
          aria-controls={explanationId}
          onClick={() => setExplanationOpen((open) => !open)}
        >
          Why are actions unavailable?
        </button>
        <p id={explanationId} hidden={!explanationOpen}>
          {kind === 'preview'
            ? 'This is a read-only preview.'
            : 'The browser session has no approval API yet. Approvals still go through the authenticated team API.'}{' '}
          Only the Go API can validate current versions, digests and owner authority.
        </p>
      </section>
      <section className={`${ui.card} ${styles.boundary}`}>
        <Icon name="lock" />
        <div>
          <h2>Lease &amp; fence telemetry</h2>
          <p>Unavailable. The browser never invents a heartbeat or releases a quarantined run.</p>
        </div>
      </section>
    </aside>
  )
}
