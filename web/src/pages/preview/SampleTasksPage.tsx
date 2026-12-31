import { Link, useSearchParams } from 'react-router'
import { ledger, number, totals } from '../../features/usage/model'
import {
  memberName,
  members,
  statuses,
  tasks,
  type TaskStatus,
} from '../../features/workspace/fixtures'
import { useWorkspace } from '../../features/workspace/useWorkspace'
import { PageHeader } from '../../components/PageHeader'
import { StatusBadge, type Tone } from '../../components/StatusBadge'
import ui from '../../components/ui.module.css'
import styles from '../../features/workspace/Workspace.module.css'

const tones: Record<TaskStatus, Tone> = {
  Queued: 'neutral',
  'Awaiting approval': 'attention',
  'In progress': 'active',
  'Needs attention': 'danger',
  'Draft ready': 'success',
}

export function SampleTasksPage({ mine = false }: { mine?: boolean }) {
  const { user, available, scope, validScope, query } = useWorkspace()
  const [params, setParams] = useSearchParams()
  const status = params.get('status') ?? ''
  const assignee = params.get('assignee') ?? ''
  const search = params.get('search') ?? ''
  function filter(key: string, value: string) {
    const next = new URLSearchParams(params)
    if (value) next.set(key, value)
    else next.delete(key)
    setParams(next, { replace: true })
  }
  const scoped = validScope
    ? tasks.filter(
        (task) =>
          available.some((project) => project.id === task.projectId) &&
          (scope === 'all' || task.projectId === scope) &&
          (!mine || task.assignee === user.id),
      )
    : []
  const visible = scoped.filter(
    (task) =>
      (!status || task.status === status) &&
      (mine || !assignee || task.assignee === assignee) &&
      `${task.id} ${task.title}`.toLowerCase().includes(search.toLowerCase()),
  )
  const project = available.find((item) => item.id === scope)
  return (
    <section className={ui.page}>
      <PageHeader
        title={mine ? 'My Tasks' : 'Project tasks'}
        breadcrumb={`Synthetic workspace / ${
          project ? `${project.organization} / ${project.name}` : 'All permitted projects'
        }`}
        actions={
          <span className={ui.segments}>
            <Link to={`/preview/tasks${query()}`} aria-current={mine ? undefined : 'page'}>
              All tasks
            </Link>
            <Link to={`/preview/tasks/mine${query()}`} aria-current={mine ? 'page' : undefined}>
              Assigned to me
            </Link>
          </span>
        }
      >
        {mine
          ? `Assigned to ${user.name}. Requesting or approving a task does not make you its assignee.`
          : 'A shared view of work, with a clear project and accountable person on every task.'}
      </PageHeader>
      {!validScope ? (
        <div role="status" className={ui.state}>
          Project unavailable for the preview owner. Choose a permitted project above.
        </div>
      ) : (
        <>
          <div className={styles.stats}>
            <div>
              <strong>{scoped.length}</strong>
              <span>Tasks in scope</span>
            </div>
            <div>
              <strong>
                {
                  scoped.filter(
                    (task) => task.approver === user.id && task.status === 'Awaiting approval',
                  ).length
                }
              </strong>
              <span>Awaiting your approval · mock</span>
            </div>
            <div>
              <strong>{scope === 'all' ? available.length : 1}</strong>
              <span>Projects in scope</span>
            </div>
          </div>
          <div className={ui.filters}>
            <label>
              Search tasks
              <input
                type="search"
                placeholder="Task ID or title"
                value={search}
                onChange={(event) => filter('search', event.target.value)}
              />
            </label>
            <label>
              Status
              <select value={status} onChange={(event) => filter('status', event.target.value)}>
                <option value="">All statuses</option>
                {statuses.map((value) => (
                  <option key={value}>{value}</option>
                ))}
              </select>
            </label>
            {!mine && (
              <label>
                <span id="assignee-label">Assignee</span>
                <select
                  aria-labelledby="assignee-label"
                  value={assignee}
                  onChange={(event) => filter('assignee', event.target.value)}
                >
                  <option value="">All members</option>
                  {members
                    .filter((member) =>
                      available.some(
                        (item) =>
                          (scope === 'all' || item.id === scope) && member.id in item.members,
                      ),
                    )
                    .map((member) => (
                      <option key={member.id} value={member.id}>
                        {member.name}
                      </option>
                    ))}
                </select>
              </label>
            )}
            <button
              onClick={() => setParams(new URLSearchParams({ user: user.id, project: scope }))}
            >
              Clear filters
            </button>
          </div>
          <p className={ui.small} role="status">
            {visible.length} matching tasks
          </p>
          <div className={styles.list}>
            {visible.map((task) => {
              const taskProject = available.find((item) => item.id === task.projectId)!
              return (
                <article className={styles.task} key={task.id}>
                  <div>
                    <p className={ui.small}>
                      {taskProject.organization} / {taskProject.name} · {task.id}
                    </p>
                    <h2>
                      <Link
                        to={`/preview/projects/${task.projectId}/tasks/${task.id}${query(task.projectId)}`}
                      >
                        {task.title}
                      </Link>
                    </h2>
                    <p>{task.description}</p>
                    <div className={styles.people}>
                      <span>
                        Assignee: <strong>{memberName(task.assignee)}</strong>
                      </span>
                      <span>Approver: {memberName(task.approver)}</span>
                      <span>
                        Tokens used · mock:{' '}
                        {number(totals(ledger.filter((entry) => entry.taskId === task.id)).total)}
                      </span>
                    </div>
                  </div>
                  <div className={styles.tags}>
                    <StatusBadge tone={tones[task.status]} label={task.status} />
                    <small>{task.priority} priority</small>
                  </div>
                </article>
              )
            })}
            {!visible.length && (
              <div className={ui.state}>
                <h2>No matching tasks</h2>
                <p>Try another filter or project. No new work has been created.</p>
              </div>
            )}
          </div>
          <section className={styles.members}>
            <h2>Project membership · illustrative</h2>
            <p>
              Membership controls visibility in this fixture. My Tasks is only an assignment filter;
              real authorization belongs to the Go API.
            </p>
            {available
              .filter((item) => scope === 'all' || item.id === scope)
              .map((item) => (
                <div key={item.id}>
                  <h3>
                    {item.organization} / {item.name}
                  </h3>
                  <p>
                    {Object.entries(item.members)
                      .map(([id, role]) => `${memberName(id)} — ${role}`)
                      .join(' · ')}
                  </p>
                </div>
              ))}
          </section>
        </>
      )}
    </section>
  )
}
