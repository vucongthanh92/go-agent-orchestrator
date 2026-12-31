import { useRef, useState, type FormEvent } from 'react'
import { mutation, WorkspaceError, workspaceRequest } from './api'
import styles from '../../components/ui.module.css'

type Input = { title: string; description: string; base_sha: string }
type Receipt = { task_id: string; run_id: string; state: string }

export function CreateManualTask({
  project,
  csrf,
  disabled,
  repository,
  branch,
  onCreated,
}: {
  project: string
  csrf: string
  disabled: boolean
  repository?: string
  branch?: string
  onCreated?: () => void
}) {
  const intent = useRef<{ key: string; body: Input } | null>(null)
  const [busy, setBusy] = useState(false)
  const [retry, setRetry] = useState(false)
  const [error, setError] = useState('')
  const [receipt, setReceipt] = useState<Receipt | null>(null)

  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    if (busy || disabled) return
    const form = event.currentTarget
    if (!intent.current) {
      const data = new FormData(form)
      intent.current = {
        key: crypto.randomUUID(),
        body: {
          title: String(data.get('title')).trim(),
          description: String(data.get('description')).trim(),
          base_sha: String(data.get('base_sha')).trim(),
        },
      }
    }
    setBusy(true)
    setError('')
    setReceipt(null)
    try {
      const result = await workspaceRequest<Receipt>(
        `workspace/projects/${project}/tasks`,
        mutation(csrf, intent.current.body, intent.current.key),
      )
      setReceipt(result)
      onCreated?.()
      intent.current = null
      setRetry(false)
      form.reset()
    } catch (caught) {
      if (!retry && caught instanceof WorkspaceError && caught.status === 422) {
        intent.current = null
        setRetry(false)
        setError('Use a commit SHA reachable from the linked target branch.')
      } else if (caught instanceof WorkspaceError && caught.status === 400) {
        intent.current = null
        setRetry(false)
        setError('Enter a title, description and full 40-character commit SHA.')
      } else {
        setRetry(true)
        setError('Task creation could not be confirmed. Retry the same request.')
      }
    } finally {
      setBusy(false)
    }
  }

  return (
    <section className={styles.card}>
      <h2>Create manual task</h2>
      {repository && (
        <p>
          Repository <code>{repository.replace('https://github.com/', '')}</code>, branch{' '}
          <code>{branch ?? 'unavailable'}</code>. Copy a full commit SHA from that branch. The
          server checks that the commit is reachable before it creates the task.
        </p>
      )}
      <form onSubmit={(event) => void submit(event)}>
        <label>
          Task title
          <input name="title" required maxLength={256} readOnly={busy || retry} />
        </label>
        <label>
          Task description
          <textarea name="description" required maxLength={3000} readOnly={busy || retry} />
        </label>
        <label>
          Commit SHA
          <input
            name="base_sha"
            className={styles.mono}
            required
            pattern="[A-Fa-f0-9]{40}"
            maxLength={40}
            readOnly={busy || retry}
          />
        </label>
        <button className={styles.primary} disabled={busy || disabled}>
          {busy ? 'Verifying commit…' : retry ? 'Retry same request' : 'Create task'}
        </button>
      </form>
      {error && (
        <p role="alert" className={styles.error}>
          {error}
        </p>
      )}
      {receipt && (
        <p role="status">
          Task {receipt.task_id} created with run {receipt.run_id}.
        </p>
      )}
    </section>
  )
}
