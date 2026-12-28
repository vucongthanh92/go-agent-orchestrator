import { useRef, useState, type FormEvent } from 'react'
import { mutation, workspaceRequest, WorkspaceError } from './api'
import styles from '../../pages/InboxPage.module.css'

type View = {
  name: string
  lifecycle_version: number
  archived_at: string | null
  blockers: { code: string; count: number }[]
}
type Props = {
  kind: 'organization' | 'project'
  resource: { id: string; archived_at: string | null }
  csrf: string
  disabled: boolean
  onWorking: (active: boolean) => void
  onChanged: () => Promise<void>
}
const reasons: Record<string, string> = {
  unfinished_runs: 'Unfinished runs',
  unconfirmed_stop: 'Runtime stop not confirmed',
  pending_publication: 'Publication needs reconciliation',
  unsettled_quota: 'Unsettled reservations',
  reserved_quota: 'Reserved quota',
  active_projects: 'Archive child projects first',
  parent_archived: 'Restore the organization first',
}
export function LifecycleControl({ kind, resource, csrf, disabled, onWorking, onChanged }: Props) {
  const [open, setOpen] = useState(false)
  const [view, setView] = useState<View | null>(null)
  const [confirmation, setConfirmation] = useState('')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const [frozen, setFrozen] = useState(false)
  const [conflict, setConflict] = useState(false)
  const [saved, setSaved] = useState(false)
  const intent = useRef<{
    key: string
    action: string
    body: { confirm_name: string; expected_version: number }
  } | null>(null)
  const confirmed = useRef(false)
  const action = view
    ? view.archived_at
      ? 'restore'
      : 'archive'
    : resource.archived_at
      ? 'restore'
      : 'archive'
  const title = action === 'archive' ? 'Archive' : 'Restore'
  const path = `workspace/${kind === 'organization' ? 'organizations' : 'projects'}/${resource.id}`
  function close() {
    setOpen(false)
    onWorking(false)
    setView(null)
    setConfirmation('')
    setError('')
    setFrozen(false)
    setConflict(false)
    setSaved(false)
    intent.current = null
    confirmed.current = false
  }
  async function inspect() {
    setBusy(true)
    setError('')
    setConfirmation('')
    try {
      setView(await workspaceRequest<View>(`${path}/lifecycle`))
      setConflict(false)
      setFrozen(false)
      intent.current = null
    } catch {
      setView(null)
      setError('Could not check current status. No archive or restore was sent.')
    } finally {
      setBusy(false)
    }
  }
  async function refresh() {
    setBusy(true)
    setError('')
    try {
      await onChanged()
      close()
    } catch {
      setError('Refresh is unconfirmed. Retry refresh before another operation.')
    } finally {
      setBusy(false)
    }
  }
  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    if (!view || busy || conflict || view.blockers.length || confirmation !== view.name) return
    if (!intent.current)
      intent.current = {
        key: crypto.randomUUID(),
        action,
        body: { confirm_name: confirmation, expected_version: view.lifecycle_version },
      }
    setBusy(true)
    setFrozen(true)
    setError('')
    try {
      if (!confirmed.current) {
        await workspaceRequest(
          `${path}/${intent.current.action}`,
          mutation(csrf, intent.current.body, intent.current.key),
        )
        confirmed.current = true
        setSaved(true)
      }
      await onChanged()
      close()
    } catch (e) {
      if (confirmed.current)
        setError(
          'Change confirmed on the server. Refresh current workspaces; do not submit it again.',
        )
      else if (e instanceof WorkspaceError && [400, 401, 403, 409].includes(e.status)) {
        setConflict(true)
        setFrozen(false)
        intent.current = null
        setError(
          'Workspace changed, access was revoked, or blockers remain. Check current status and review again.',
        )
      } else
        setError(
          'Result unknown. Retry the same request or refresh current workspaces before another operation.',
        )
    } finally {
      setBusy(false)
    }
  }
  if (!open)
    return (
      <button
        disabled={disabled}
        onClick={() => {
          setOpen(true)
          onWorking(true)
          void inspect()
        }}
      >
        {title} {kind}
      </button>
    )
  return (
    <section aria-label={`${title} ${kind} confirmation`}>
      <h3>
        {title} {kind}
      </h3>
      {view && (
        <>
          <p>{view.name}</p>
          <p>
            {action === 'archive'
              ? 'Keep task/run history and pause this workspace. No runs will be cancelled automatically.'
              : kind === 'organization'
                ? 'Restore this organization. Its projects stay archived until restored separately.'
                : 'Restore the previous project state. Sources and old project sessions stay paused; select the project again when ready.'}
          </p>
          {view.blockers.length > 0 && (
            <div role="status">
              <strong>{title} blocked</strong>
              <ul>
                {view.blockers.map((blocker) => (
                  <li key={blocker.code}>
                    {reasons[blocker.code] ?? blocker.code}: {blocker.count}
                  </li>
                ))}
              </ul>
            </div>
          )}
          <form onSubmit={(event) => void submit(event)}>
            <label>
              Type the name to {action}
              <input
                value={confirmation}
                onChange={(event) => setConfirmation(event.target.value)}
                disabled={busy || frozen || view.blockers.length > 0}
                autoComplete="off"
              />
            </label>
            <button
              className={styles.primary}
              disabled={
                busy || conflict || saved || view.blockers.length > 0 || confirmation !== view.name
              }
            >
              {busy ? 'Working…' : frozen ? 'Retry same request' : `Confirm ${action}`}
            </button>
          </form>
        </>
      )}
      <div className={styles.actions}>
        {!frozen && (
          <button type="button" disabled={busy} onClick={close}>
            Cancel
          </button>
        )}
        {(!frozen || conflict) && (
          <button type="button" disabled={busy} onClick={() => void inspect()}>
            Check current status
          </button>
        )}
        {frozen && !conflict && (
          <button type="button" disabled={busy} onClick={() => void refresh()}>
            Refresh workspaces
          </button>
        )}
      </div>
      {error && (
        <p role="alert" className={styles.error}>
          {error}
        </p>
      )}
    </section>
  )
}
