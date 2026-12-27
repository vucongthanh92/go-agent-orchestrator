import { Link, useParams } from 'react-router'
import { TaskUsage } from '../features/usage/TaskUsage'
import { memberName, tasks } from '../features/workspace/fixtures'
import { useWorkspace } from '../features/workspace/useWorkspace'
import styles from '../features/workspace/Workspace.module.css'

export function TaskDetailPage() {
  const { projectId, taskId } = useParams()
  const { user, available, query } = useWorkspace()
  const project = available.find((item) => item.id === projectId)
  const task = tasks.find((item) => item.id === taskId && item.projectId === projectId)
  if (!project || !task)
    return (
      <section className={styles.page}>
        <h1>Task unavailable</h1>
        <p>Unknown task, mismatched project, or no membership for this demo persona.</p>
        <Link to={`/my-tasks${query('all')}`}>Return to My Tasks</Link>
      </section>
    )
  return (
    <section className={styles.page}>
      <Link className={styles.back} to={`/tasks${query(project.id)}`}>
        ← {project.name} tasks
      </Link>
      <p className={styles.eyebrow}>
        {project.organization} / {project.name} / {task.id}
      </p>
      <h1>{task.title}</h1>
      <p className={styles.intro}>{task.description}</p>
      <div className={styles.detailGrid}>
        <div>
          <section className={styles.panel}>
            <h2>Acceptance criteria</h2>
            <ul>
              {task.acceptance.map((criterion) => (
                <li key={criterion}>{criterion}</li>
              ))}
            </ul>
            <p>Synthetic expectations, not verified test evidence.</p>
          </section>
          <TaskUsage taskId={task.id} />
          <section className={styles.panel}>
            <h2>Run history</h2>
            <p>
              A task describes work; each run is a separate attempt. All entries here are fixtures.
            </p>
            {task.runs.length ? (
              task.runs.map((run) => (
                <article className={styles.run} key={run.id}>
                  <h3>{run.id}</h3>
                  <code>{run.state}</code>
                  <p>{run.note}</p>
                </article>
              ))
            ) : (
              <p>No runs yet. This sample task is queued.</p>
            )}
          </section>
          <section className={styles.panel}>
            <h2>Explore the workflow</h2>
            <p>
              The separate interactive demo always uses its own credit fixture. It does not modify
              this task.
            </p>
            <Link to="/demo">Open standalone workflow demo</Link>
          </section>
        </div>
        <aside className={styles.panel}>
          <h2>Responsibility</h2>
          <dl className={styles.responsibility}>
            <dt>Requester</dt>
            <dd>{memberName(task.requester)}</dd>
            <dt>Assignee</dt>
            <dd>{memberName(task.assignee)}</dd>
            <dt>Designated approver</dt>
            <dd>{memberName(task.approver)}</dd>
            <dt>Status · mock</dt>
            <dd>{task.status}</dd>
            <dt>Priority</dt>
            <dd>{task.priority}</dd>
            <dt>Your project role · mock</dt>
            <dd>{project.members[user.id]}</dd>
            <dt>Repository · mock</dt>
            <dd>{project.repository}</dd>
          </dl>
          <p>
            Assignment does not grant approval rights. Agent profiles are separate from human
            membership.
          </p>
          <button disabled>Real approval unavailable</button>
          <button disabled>Edit assignment unavailable</button>
        </aside>
      </div>
    </section>
  )
}
