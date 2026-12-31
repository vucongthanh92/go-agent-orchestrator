import { Link } from 'react-router'
import { CopyValue } from '../../components/CopyValue'
import { StatusBadge } from '../../components/StatusBadge'
import type { InboxItem } from '../inbox/api'
import { latestRun, runView, type RunRecord, type TaskRecord } from './states'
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
            <th scope="col">Source issue</th>
            <th scope="col">State</th>
            <th scope="col">Required action</th>
            <th scope="col">Attempts</th>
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
                </th>
                <td data-label="Source issue">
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
                <td data-label="Attempts">{task.runs.length}</td>
                <td data-label="Created">{new Date(task.created_at).toLocaleString()}</td>
              </tr>
            )
          })}
        </tbody>
      </table>
    </div>
  )
}

type RunProps = { rows: RunRow[]; items: InboxItem[] | undefined }

export function RunTable({ rows, items }: RunProps) {
  return (
    <div className={ui.tableWrap}>
      <table className={ui.table}>
        <thead>
          <tr>
            <th scope="col">Run</th>
            <th scope="col">Task</th>
            <th scope="col">Attempt</th>
            <th scope="col">State</th>
            <th scope="col">Stop reason</th>
            <th scope="col">Base</th>
          </tr>
        </thead>
        <tbody>
          {rows.map(({ task, run, attempt }) => {
            const view = runView(run)
            return (
              <tr key={run.run_id}>
                <th scope="row">
                  <Link to={`/runs/${run.run_id}`}>
                    <code>{`${run.run_id.slice(0, 8)}…${run.run_id.slice(-4)}`}</code>
                  </Link>
                </th>
                <td data-label="Task">
                  <Link to={`/tasks/${task.id}`}>{taskTitle(items, task.id)}</Link>
                </td>
                <td data-label="Attempt">{attempt}</td>
                <td data-label="State">
                  <StatusBadge tone={view.tone} label={view.label} />
                </td>
                <td data-label="Stop reason">
                  {run.stop_reason ? <code>{run.stop_reason}</code> : 'None'}
                </td>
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
