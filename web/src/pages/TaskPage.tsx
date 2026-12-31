import { Link, useParams } from 'react-router'
import { PageHeader } from '../components/PageHeader'
import { StatusBadge } from '../components/StatusBadge'
import type { Project } from '../features/onboarding/api'
import { RecordLookup } from '../features/records/RecordLookup'
import { RunTable } from '../features/records/RecordTables'
import { latestRun, runView, type TaskRecord } from '../features/records/states'
import { sourceIssue, taskTitle, useIntake } from '../features/records/useProjectRecords'
import { ProjectGate } from '../features/session/ProjectGate'
import ui from '../components/ui.module.css'
import runStyles from '../features/runs/Run.module.css'

export function TaskPage() {
  const { taskId = '' } = useParams()
  return (
    <section className={ui.page}>
      <ProjectGate>
        {(project) => (
          <RecordLookup project={project.id} noun="task" find={(task) => task.id === taskId}>
            {(task) => <TaskDetail project={project} task={task} />}
          </RecordLookup>
        )}
      </ProjectGate>
    </section>
  )
}

function TaskDetail({ project, task }: { project: Project; task: TaskRecord }) {
  const items = useIntake(project.id).data?.items
  const issue = sourceIssue(items, task.id)
  const run = latestRun(task)
  const view = run && runView(run)
  const rows = task.runs.map((row, index) => ({ task, run: row, attempt: index + 1 })).reverse()
  return (
    <>
      <PageHeader
        title={taskTitle(items, task.id)}
        breadcrumb={<Link to="/tasks">Tasks</Link>}
        actions={view && <StatusBadge tone={view.tone} label={view.label} />}
      />
      <div className={runStyles.layout}>
        <div className={runStyles.main}>
          <section className={ui.card}>
            <h2>Request</h2>
            {issue ? (
              <pre>{issue.snapshot.body || 'No description provided.'}</pre>
            ) : (
              <p>
                The description is unavailable. It comes from the source ticket, and this task was
                created manually or its ticket is not in the loaded Inbox page.
              </p>
            )}
          </section>
          <h2>Execution attempts</h2>
          {rows.length ? <RunTable rows={rows} oneTask /> : <p>No run recorded.</p>}
        </div>
        <aside className={ui.card} aria-label="Task facts">
          <h2>Next action</h2>
          <p>{view?.next ?? 'Unavailable'}</p>
          {run && (
            <p>
              <Link className={ui.primary} to={`/runs/${run.run_id}`}>
                Open current run
              </Link>
            </p>
          )}
          <dl className={ui.facts}>
            <dt>Repository</dt>
            <dd>{project.repository.replace('https://github.com/', '') || 'Not linked'}</dd>
            <dt>Source ticket</dt>
            <dd>
              {issue ? (
                <a href={issue.snapshot.url} target="_blank" rel="noreferrer">
                  {issue.snapshot.key}
                </a>
              ) : (
                'Unavailable'
              )}
            </dd>
            <dt>Priority</dt>
            <dd>Unavailable</dd>
            <dt>Estimate</dt>
            <dd>Unavailable</dd>
            <dt>Created</dt>
            <dd>{new Date(task.created_at).toLocaleString()}</dd>
            <dt>Task ID</dt>
            <dd>
              <code>{task.id}</code>
            </dd>
          </dl>
        </aside>
      </div>
    </>
  )
}
