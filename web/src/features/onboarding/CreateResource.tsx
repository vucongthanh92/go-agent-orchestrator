import { useRef, useState, type FormEvent } from 'react'
import { mutation, workspaceRequest } from './api'
import styles from '../../components/ui.module.css'

type Props = {
  title: string
  path: string
  csrf: string
  disabled?: boolean
  note?: string
  parent?: { org_id: string }
  onCreated: (id: string) => Promise<void>
}
export function CreateResource({
  title,
  path,
  csrf,
  parent,
  onCreated,
  note,
  disabled = false,
}: Props) {
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const [frozen, setFrozen] = useState(false)
  const intent = useRef<{ key: string; body: { name: string; org_id?: string } } | null>(null)
  async function create(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    const form = event.currentTarget
    if (!intent.current) {
      intent.current = {
        key: crypto.randomUUID(),
        body: { name: String(new FormData(form).get('name') ?? '').trim(), ...parent },
      }
    }
    setFrozen(true)
    setBusy(true)
    setError('')
    try {
      const receipt = await workspaceRequest<{ id: string }>(
        path,
        mutation(csrf, intent.current.body, intent.current.key),
      )
      await onCreated(receipt.id)
      intent.current = null
      setFrozen(false)
      form.reset()
    } catch (e) {
      setError(e instanceof Error ? e.message : 'Creation not confirmed. Refresh to reconcile.')
    } finally {
      setBusy(false)
    }
  }
  return (
    <section className={styles.card}>
      <h2>{title}</h2>
      {note && <p>{note}</p>}
      <form onSubmit={(event) => void create(event)}>
        <label>
          {title === 'Create organization' ? 'Organization name' : 'Project name'}
          <input
            name="name"
            required
            maxLength={120}
            readOnly={frozen}
            disabled={busy || disabled}
          />
        </label>
        <button className={styles.primary} disabled={busy || disabled}>
          {busy ? 'Saving…' : frozen ? 'Retry same request' : title}
        </button>
      </form>
      {error && (
        <p role="alert" className={styles.error}>
          {error}
        </p>
      )}
      {frozen && !busy && (
        <p>
          Input and request key are frozen. Refresh the workspace before creating another resource.
        </p>
      )}
    </section>
  )
}
