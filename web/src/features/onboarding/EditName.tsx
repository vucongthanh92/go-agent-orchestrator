import { useRef, useState, type FormEvent } from 'react'
import { mutation, workspaceRequest, WorkspaceError } from './api'
import styles from '../../pages/InboxPage.module.css'

type Props = {
  kind: 'organization' | 'project'
  resource: { id: string; name: string; name_version: number }
  csrf: string
  disabled?: boolean
  onEditing: (editing: boolean) => void
  onRefresh: () => Promise<void>
}
type Intent = { key: string; body: { name: string; expected_version: number } }
export function EditName({ kind, resource, csrf, disabled = false, onEditing, onRefresh }: Props) {
  const [editing, setEditing] = useState(false)
  const [draft, setDraft] = useState('')
  const [version, setVersion] = useState(0)
  const [original, setOriginal] = useState('')
  const [busy, setBusy] = useState(false)
  const [frozen, setFrozen] = useState(false)
  const [conflict, setConflict] = useState(false)
  const [saved, setSaved] = useState(false)
  const [error, setError] = useState('')
  const intent = useRef<Intent | null>(null)
  const confirmed = useRef(false)
  const name = draft.trim()
  const valid =
    name.length > 0 && new TextEncoder().encode(name).length <= 120 && !/\p{Cc}/u.test(name)
  function close() {
    setEditing(false)
    onEditing(false)
    intent.current = null
    confirmed.current = false
    setFrozen(false)
    setConflict(false)
    setSaved(false)
    setError('')
  }
  async function refresh() {
    setBusy(true)
    setError('')
    try {
      await onRefresh()
      close()
    } catch {
      setError('Refresh was not confirmed. Keep this form open and try refreshing again.')
    } finally {
      setBusy(false)
    }
  }
  async function save(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    if (!valid || conflict || busy) return
    if (!intent.current)
      intent.current = { key: crypto.randomUUID(), body: { name, expected_version: version } }
    setFrozen(true)
    setBusy(true)
    setError('')
    try {
      if (!confirmed.current) {
        await workspaceRequest(
          `workspace/${kind === 'organization' ? 'organizations' : 'projects'}/${resource.id}`,
          {
            ...mutation(csrf, intent.current.body, intent.current.key),
            method: 'PATCH',
          },
        )
        confirmed.current = true
        setSaved(true)
      }
      await onRefresh()
      close()
    } catch (e) {
      if (confirmed.current)
        setError(
          'Name saved on the server. Refresh the workspace to load current values; no further save is needed.',
        )
      else if (e instanceof WorkspaceError && e.status === 409) {
        setConflict(true)
        setError(
          'This name or request changed elsewhere. Refresh current names, then review your edit again.',
        )
      } else if (e instanceof WorkspaceError && [400, 401, 403].includes(e.status)) {
        intent.current = null
        setFrozen(false)
        setError(e.message)
      } else
        setError(
          'Save result is unknown. Retry the same save or refresh current names before editing again.',
        )
    } finally {
      setBusy(false)
    }
  }
  if (!editing)
    return (
      <button
        disabled={disabled}
        onClick={() => {
          setDraft(resource.name)
          setOriginal(resource.name)
          setVersion(resource.name_version)
          setEditing(true)
          onEditing(true)
        }}
      >
        Edit {kind}
      </button>
    )
  return (
    <form onSubmit={(event) => void save(event)} aria-label={`Edit ${kind} name`}>
      <label>
        New {kind} name
        <input
          value={draft}
          onChange={(event) => setDraft(event.target.value)}
          required
          maxLength={120}
          readOnly={frozen}
          disabled={busy}
        />
      </label>
      <p className={styles.small}>
        Change the local display name. Repository connection and task history stay the same.
      </p>
      {!valid && <p>Use a shorter, non-empty name without line breaks.</p>}
      <div className={styles.actions}>
        <button
          className={styles.primary}
          disabled={busy || !valid || conflict || saved || (!frozen && name === original)}
        >
          {busy ? 'Working…' : frozen ? 'Retry same save' : 'Save name'}
        </button>
        {!frozen && (
          <button type="button" disabled={busy} onClick={close}>
            Cancel
          </button>
        )}
        {frozen && (
          <button type="button" disabled={busy} onClick={() => void refresh()}>
            Refresh current names
          </button>
        )}
      </div>
      {error && (
        <p role="alert" className={styles.error}>
          {error}
        </p>
      )}
    </form>
  )
}
