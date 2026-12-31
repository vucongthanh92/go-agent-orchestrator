import { useState } from 'react'
import { workspaceRequest } from './api'
import styles from '../../components/ui.module.css'
type History = {
  tasks: {
    id: string
    created_at: string
    runs: { run_id: string; state: string; stop_reason: string | null; execution?: string }[]
  }[]
  next_cursor: string
}
export function ProjectHistory({ project }: { project: string }) {
  const [history, setHistory] = useState<History | null>(null)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  async function load(cursor = '') {
    setBusy(true)
    setError('')
    try {
      const result = await workspaceRequest<History>(
        `workspace/projects/${project}/history${cursor ? `?before=${encodeURIComponent(cursor)}` : ''}`,
      )
      setHistory((previous) => ({
        ...result,
        tasks: cursor ? [...(previous?.tasks ?? []), ...result.tasks] : result.tasks,
      }))
    } catch {
      setError(
        'History unavailable. Check the session and refresh; no preview records are substituted.',
      )
    } finally {
      setBusy(false)
    }
  }
  return (
    <section className={styles.card}>
      <h2>Task &amp; run history</h2>
      <p>Retained project records, available while archived. Read only.</p>
      <button disabled={busy} onClick={() => void load()}>
        Load history
      </button>
      {error && (
        <p role="alert" className={styles.error}>
          {error}
        </p>
      )}
      {history?.tasks.length === 0 && <p>No tasks recorded for this project.</p>}
      {history?.tasks.map((task) => (
        <article key={task.id}>
          <h3>Task {task.id}</h3>
          <p>{new Date(task.created_at).toLocaleString()}</p>
          <ul>
            {task.runs.map((run) => (
              <li key={run.run_id}>
                Run {run.run_id} · {run.state}
                {run.execution ? ` · ${run.execution}` : ''}
                {run.stop_reason ? ` · ${run.stop_reason}` : ''}
              </li>
            ))}
          </ul>
        </article>
      ))}
      {history?.next_cursor && (
        <button disabled={busy} onClick={() => void load(history.next_cursor)}>
          Load older tasks
        </button>
      )}
    </section>
  )
}
