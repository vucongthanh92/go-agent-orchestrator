import { Link } from 'react-router'
import { tasks } from '../../features/workspace/fixtures'
import { useWorkspace } from '../../features/workspace/useWorkspace'
import {
  agents,
  agentBudget,
  budget,
  ledger,
  number,
  resetHistory,
  snapshot,
  totals,
  windowLabel,
} from '../../features/usage/model'
import { PageHeader } from '../../components/PageHeader'
import ui from '../../components/ui.module.css'
import styles from '../../features/usage/Usage.module.css'

export function SampleUsagePage() {
  const { available, scope, validScope, query } = useWorkspace()
  const visibleProjects = available.filter((project) => scope === 'all' || project.id === scope)
  const visibleTasks = validScope
    ? tasks.filter((task) => visibleProjects.some((project) => project.id === task.projectId))
    : []
  const scopedEntries = ledger.filter((entry) =>
    visibleTasks.some((task) => task.id === entry.taskId),
  )
  const aggregate = totals(scopedEntries)
  return (
    <section className={ui.page}>
      <PageHeader title="Tokens & budgets">
        Synthetic snapshot: {snapshot}. Fixed sample window: {windowLabel}. These values do not
        update with the clock.
      </PageHeader>
      <div className={ui.warning}>
        <strong>Provider quota unavailable.</strong> Actual provider tokens remaining, subscription
        reset count and next provider reset are unknown. No provider account is connected.
      </div>
      {!validScope ? (
        <p role="status">Project unavailable for the preview owner.</p>
      ) : (
        <>
          <section className={ui.card}>
            <h2>Usage in selected project scope</h2>
            <p>Shared project usage includes all members, not just My Tasks.</p>
            <div className={styles.metrics}>
              <div>
                <span>Total tokens used</span>
                <strong>{number(aggregate.total)}</strong>
              </div>
              <div>
                <span>Input tokens</span>
                <strong>{number(aggregate.input)}</strong>
              </div>
              <div>
                <span>Output tokens</span>
                <strong>{number(aggregate.output)}</strong>
              </div>
            </div>
          </section>
          {visibleProjects.map((project) => (
            <section key={project.id} className={ui.card}>
              <p className={ui.small}>{project.organization}</p>
              <h2>{project.name} · agent budgets</h2>
              <div className={styles.agents}>
                {agents.map((agent) => {
                  const projectTaskIds = visibleTasks
                    .filter((task) => task.projectId === project.id)
                    .map((task) => task.id)
                  const usage = totals(
                    scopedEntries.filter(
                      (entry) =>
                        projectTaskIds.includes(entry.taskId) && entry.agentId === agent.id,
                    ),
                  )
                  const allocation = agentBudget(project.id, agent.id)
                  const balance = budget(allocation.limit, usage.total, allocation.reserved)
                  return (
                    <article className={styles.agent} key={agent.id}>
                      <h3>{agent.name}</h3>
                      <p>
                        {agent.mode} · priority {agent.priority}
                      </p>
                      <dl>
                        <dt>Used in sample window</dt>
                        <dd>{number(usage.total)} tokens</dd>
                        <dt>Input / output</dt>
                        <dd>
                          {number(usage.input)} / {number(usage.output)}
                        </dd>
                        <dt>Remaining project-agent budget</dt>
                        <dd>{number(balance.remaining)} tokens</dd>
                        <dt>Configured limit / reserved</dt>
                        <dd>
                          {number(allocation.limit)} / {number(allocation.reserved)} tokens
                        </dd>
                        <dt>Budget resets recorded</dt>
                        <dd>{resetHistory.length} in retained sample history</dd>
                        <dt>Next scheduled budget reset</dt>
                        <dd>2026-12-27 00:00 UTC · fixture</dd>
                      </dl>
                      <progress
                        aria-label={`${project.name} ${agent.name} budget consumed or reserved`}
                        max={allocation.limit}
                        value={Math.min(allocation.limit, usage.total + allocation.reserved)}
                      />
                      {balance.overage > 0 && (
                        <p>Over budget by {number(balance.overage)} tokens.</p>
                      )}
                      <details>
                        <summary>Budget reset history</summary>
                        <ul>
                          {resetHistory.map((event) => (
                            <li key={event.at}>
                              {event.at} — {event.reason} · mock
                            </li>
                          ))}
                        </ul>
                      </details>
                    </article>
                  )
                })}
              </div>
              <p>
                Each project-agent has its own daily allowance. Reset rolls over the window counter;
                it never erases task usage or grants extra provider quota. There is no manual reset
                action.
              </p>
            </section>
          ))}
          <section className={ui.card}>
            <h2>Usage by task</h2>
            <ul className={styles.taskList}>
              {visibleTasks.map((task) => (
                <li key={task.id}>
                  <Link
                    to={`/preview/projects/${task.projectId}/tasks/${task.id}${query(task.projectId)}`}
                  >
                    {task.id} · {task.title}
                  </Link>
                  <span>
                    {number(
                      totals(scopedEntries.filter((entry) => entry.taskId === task.id)).total,
                    )}{' '}
                    tokens
                  </span>
                </li>
              ))}
            </ul>
          </section>
        </>
      )}
    </section>
  )
}
