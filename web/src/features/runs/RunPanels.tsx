import { useState } from 'react'
import { EmptyState } from '../../components/States'
import { StatusBadge } from '../../components/StatusBadge'
import type { Check, LogEvent, RunDetailModel } from './types'
import styles from './Run.module.css'
import ui from '../../components/ui.module.css'

export function Unavailable({ kind, what }: { kind: RunDetailModel['kind']; what: string }) {
  return (
    <EmptyState title={`${what} unavailable`}>
      <p>
        {kind === 'preview'
          ? 'This sample run has not reached that stage.'
          : 'The browser session cannot read this yet. Nothing is shown in its place.'}
      </p>
    </EmptyState>
  )
}

export function PlanPanel({ plan }: { plan: NonNullable<RunDetailModel['plan']> }) {
  return (
    <section className={ui.card}>
      <h2>Proposed scope</h2>
      <p>{plan.scope}</p>
      <dl className={ui.facts}>
        <dt>Allowed paths</dt>
        <dd>
          <code>{plan.allowed.join(', ')}</code>
        </dd>
        <dt>Denied paths</dt>
        <dd>
          <code>{plan.denied.join(', ')}</code>
        </dd>
        <dt>Base regression</dt>
        <dd>{plan.regression}</dd>
      </dl>
      <h2>Acceptance criteria</h2>
      <ul>
        {plan.acceptance.map((row) => (
          <li key={row}>{row}</li>
        ))}
      </ul>
    </section>
  )
}

const marks = { add: '+', remove: '-', context: ' ' }

export function DiffViewer({ changes }: { changes: NonNullable<RunDetailModel['changes']> }) {
  return (
    <>
      {changes.files.map((file) => (
        <details key={file.path} open className={ui.card}>
          <summary>
            <code>{file.path}</code> <span className={styles.added}>+{file.added}</span>{' '}
            <span className={styles.removed}>-{file.removed}</span>
          </summary>
          <pre className={styles.diff}>
            {file.lines.map((line, index) => (
              <span key={index} className={styles[line.kind]}>
                {marks[line.kind]} {line.text}
                {'\n'}
              </span>
            ))}
          </pre>
        </details>
      ))}
      <section className={ui.card}>
        <h2>Review findings</h2>
        <p>{changes.review}</p>
      </section>
    </>
  )
}

const levels = { info: 'neutral', warning: 'attention', error: 'danger' } as const

export function LogPanel({ logs }: { logs: LogEvent[] }) {
  const [stage, setStage] = useState('')
  const [level, setLevel] = useState('')
  const visible = logs.filter(
    (event) => (!stage || event.stage === stage) && (!level || event.level === level),
  )
  return (
    <section>
      <div className={ui.filters}>
        <label>
          Stage
          <select value={stage} onChange={(event) => setStage(event.target.value)}>
            <option value="">All stages</option>
            {[...new Set(logs.map((event) => event.stage))].map((name) => (
              <option key={name}>{name}</option>
            ))}
          </select>
        </label>
        <label>
          Level
          <select value={level} onChange={(event) => setLevel(event.target.value)}>
            <option value="">All levels</option>
            {Object.keys(levels).map((name) => (
              <option key={name}>{name}</option>
            ))}
          </select>
        </label>
      </div>
      {visible.length === 0 ? (
        <p role="status">No events match these filters.</p>
      ) : (
        <ol className={styles.logs}>
          {visible.map((event) => (
            <li key={`${event.at}-${event.message}`}>
              <code>{event.at}</code>
              <StatusBadge tone={levels[event.level]} label={event.level} />
              <span>{event.stage}</span>
              <div>
                {event.message}
                {event.details && (
                  <details>
                    <summary>Event details</summary>
                    <p>{event.details}</p>
                  </details>
                )}
              </div>
            </li>
          ))}
        </ol>
      )}
    </section>
  )
}

export function EvidencePanel({ checks }: { checks: Check[] }) {
  return (
    <div className={ui.tableWrap}>
      <table className={ui.table}>
        <thead>
          <tr>
            <th scope="col">Command</th>
            <th scope="col">Target</th>
            <th scope="col">Exit</th>
            <th scope="col">Result</th>
            <th scope="col">Duration</th>
          </tr>
        </thead>
        <tbody>
          {checks.map((check) => (
            <tr key={`${check.target}-${check.command}`}>
              <th scope="row">
                <code>{check.command}</code>
              </th>
              <td data-label="Target">{check.target}</td>
              <td data-label="Exit">{check.exit}</td>
              <td data-label="Result">
                <StatusBadge tone={check.exit === 0 ? 'success' : 'neutral'} label={check.result} />
              </td>
              <td data-label="Duration">{check.time}</td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  )
}
