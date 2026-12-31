import { agents, budget, ledger, number, taskBudget, totals } from './model'
import ui from '../../components/ui.module.css'
import styles from './Usage.module.css'

export function TaskUsage({ taskId }: { taskId: string }) {
  const entries = ledger.filter((entry) => entry.taskId === taskId)
  const usage = totals(entries)
  const allocation = taskBudget(taskId)
  const balance = budget(allocation.limit, usage.total, allocation.reserved)
  return (
    <section className={ui.card}>
      <p className={ui.small}>Synthetic token ledger</p>
      <h2>Task token usage</h2>
      <p>
        All fixture runs combined, including cancelled attempts. Task lifetime budget does not
        reset.
      </p>
      <div className={styles.metrics}>
        <div>
          <span>Used tokens</span>
          <strong>{number(usage.total)}</strong>
          <small>
            Input {number(usage.input)} · output {number(usage.output)}
          </small>
        </div>
        <div>
          <span>Remaining task budget</span>
          <strong>{number(balance.remaining)}</strong>
          <small>
            Limit {number(allocation.limit)} · reserved {number(allocation.reserved)}
          </small>
        </div>
      </div>
      {balance.overage > 0 && <p role="status">Over budget by {number(balance.overage)} tokens.</p>}
      <progress
        aria-label="Task token budget consumed or reserved"
        max={allocation.limit}
        value={Math.min(allocation.limit, usage.total + allocation.reserved)}
      />
      <div className={styles.agents}>
        {agents.map((agent) => {
          const total = totals(entries.filter((entry) => entry.agentId === agent.id))
          return (
            <div key={agent.id}>
              <h3>{agent.name}</h3>
              <p>
                {number(total.total)} tokens · input {number(total.input)} / output{' '}
                {number(total.output)}
              </p>
            </div>
          )
        })}
      </div>
      <details>
        <summary>Usage by run and agent</summary>
        {entries.length ? (
          <ul>
            {entries.map((entry) => (
              <li key={`${entry.runId}-${entry.agentId}`}>
                <code>{entry.runId}</code> ·{' '}
                {agents.find((agent) => agent.id === entry.agentId)?.name}:{' '}
                {number(entry.input + entry.output)} tokens
              </li>
            ))}
          </ul>
        ) : (
          <p>No usage recorded in this complete synthetic fixture. No runtime has started.</p>
        )}
      </details>
      <p>
        Remaining is the configured orchestrator allowance after usage and reservations, not
        provider credits or model context capacity.
      </p>
    </section>
  )
}
