import { Link } from 'react-router'
import { CopyValue } from '../../components/CopyValue'
import { StatusBadge } from '../../components/StatusBadge'
import type { InboxItem } from '../inbox/api'
import { latestRun, runProgress, runView, stages, type RunRecord, type TaskRecord } from './states'
import { sourceIssue, taskTitle } from './useProjectRecords'
import ui from '../../components/ui.module.css'

export type RunRow = { task: TaskRecord; run: RunRecord; attempt: number }

type TaskProps = { tasks: TaskRecord[]; items: InboxItem[] | undefined }

export function TaskTable({ tasks, items }: TaskProps) {
  return (
    <div className={ui.tableWrap}>
      <table className={ui.table}>
        <thead>
          <tr>
            <th scope="col">Task</th>
            <th scope="col">Source ticket</th>
            <th scope="col">State</th>
            <th scope="col">Required action</th>
            <th scope="col">Created</th>
          </tr>
        </thead>
        <tbody>
          {tasks.map((task) => {
            const issue = sourceIssue(items, task.id)
            const run = latestRun(task)
            const view = run && runView(run)
            return (
              <tr key={task.id}>
                <th scope="row">
                  <Link to={`/tasks/${task.id}`}>{taskTitle(items, task.id)}</Link>
                  <small>
                    {task.runs.length} {task.runs.length === 1 ? 'run' : 'runs'}
                  </small>
                </th>
                <td data-label="Source ticket">
                  {issue ? (
                    <a href={issue.snapshot.url} target="_blank" rel="noreferrer">
                      {issue.snapshot.key}
                    </a>
                  ) : (
                    'Manual or not loaded'
                  )}
                </td>
                <td data-label="State">
                  {view ? <StatusBadge tone={view.tone} label={view.label} /> : 'No run recorded'}
                </td>
                <td data-label="Required action">{view?.next ?? 'Unavailable'}</td>
                <td data-label="Created">{new Date(task.created_at).toLocaleString()}</td>
              </tr>
            )
          })}
        </tbody>
      </table>
    </div>
  )
}

// On a task page every row has the same title, so oneTask names the attempt instead.
type RunProps = { rows: RunRow[]; items?: InboxItem[]; oneTask?: boolean }

export function RunTable({ rows, items, oneTask }: RunProps) {
  return (
    <div className={ui.tableWrap}>
      <table className={ui.table}>
        <thead>
          <tr>
            <th scope="col">{oneTask ? 'Attempt' : 'Task / run'}</th>
            <th scope="col">Current step</th>
            <th scope="col">Status</th>
            <th scope="col">Progress</th>
            {!oneTask && <th scope="col">Attempt</th>}
            <th scope="col">Base</th>
          </tr>
        </thead>
        <tbody>
          {rows.map(({ task, run, attempt }) => {
            const view = runView(run)
            const progress = runProgress(run)
            return (
              <tr key={run.run_id}>
                <th scope="row">
                  <Link className={ui.rowLink} to={`/runs/${run.run_id}`}>
                    {oneTask ? `Attempt ${attempt}` : taskTitle(items, task.id)}{' '}
                    <small>{`${run.run_id.slice(0, 8)}…${run.run_id.slice(-4)}`}</small>
                  </Link>
                </th>
                <td data-label="Current step">{progress.step}</td>
                <td data-label="Status">
                  <StatusBadge tone={view.tone} label={view.label} />
                  {run.stop_reason && <small>{run.stop_reason}</small>}
                </td>
                <td data-label="Progress">
                  <Progress done={progress.done} />
                </td>
                {!oneTask && <td data-label="Attempt">{attempt}</td>}
                <td data-label="Base">
                  {run.base_sha ? <CopyValue value={run.base_sha} label="base" /> : 'Unavailable'}
                </td>
              </tr>
            )
          })}
        </tbody>
      </table>
    </div>
  )
}

function Progress({ done }: { done?: number }) {
  if (done === undefined) return 'Unavailable'
  return (
    <span className={ui.progress}>
      <progress value={done} max={stages.length} aria-label="Finished steps" />
      <small>
        {done} / {stages.length} steps
      </small>
    </span>
  )
}
