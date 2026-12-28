import { Link } from 'react-router'
import { useEffect, useRef, useState } from 'react'
import { mutation, workspaceRequest, type Project, type Repository } from './api'
import styles from '../../pages/InboxPage.module.css'
import formStyles from './onboarding.module.css'

type Props = { csrf: string; project: Project; onLinked: () => Promise<void> }
export function RepositoryLink({ csrf, project, onLinked }: Props) {
  const [rows, setRows] = useState<Repository[]>([])
  const [page, setPage] = useState(1)
  const [more, setMore] = useState(false)
  const [selected, setSelected] = useState('')
  const [busy, setBusy] = useState(true)
  const [confirmed, setConfirmed] = useState(false)
  const [frozen, setFrozen] = useState(false)
  const [error, setError] = useState('')
  const intent = useRef<{ key: string; repository: number } | null>(null)
  useEffect(() => {
    let mounted = true
    void workspaceRequest<{ repositories: Repository[]; has_more: boolean }>(
      'onboarding/repositories',
    )
      .then((result) => {
        if (mounted) {
          setRows(result.repositories)
          setMore(result.has_more)
        }
      })
      .catch((e: unknown) => {
        if (mounted) setError(e instanceof Error ? e.message : 'Repositories unavailable.')
      })
      .finally(() => {
        if (mounted) setBusy(false)
      })
    return () => {
      mounted = false
    }
  }, [])
  async function loadMore() {
    setBusy(true)
    setError('')
    try {
      const result = await workspaceRequest<{ repositories: Repository[]; has_more: boolean }>(
        `onboarding/repositories?page=${page + 1}`,
      )
      setRows((previous) => [...previous, ...result.repositories])
      setPage(page + 1)
      setMore(result.has_more)
    } catch (e) {
      setError(e instanceof Error ? e.message : 'Repositories unavailable.')
    } finally {
      setBusy(false)
    }
  }
  async function link() {
    if (!confirmed || !selected) return
    if (!intent.current) intent.current = { key: crypto.randomUUID(), repository: Number(selected) }
    setBusy(true)
    setFrozen(true)
    setError('')
    try {
      await workspaceRequest(
        'onboarding/repository',
        mutation(
          csrf,
          { project_id: project.id, repository_id: intent.current.repository },
          intent.current.key,
        ),
      )
      await onLinked()
    } catch (e) {
      setError(e instanceof Error ? e.message : 'Link not confirmed. Refresh to reconcile.')
    } finally {
      setBusy(false)
    }
  }
  return (
    <section className={styles.card}>
      <h2>Connect a public repository</h2>
      <p>
        Project: {project.name || project.id}. Linking sets a stable repository identity; it does
        not create a webhook, run an agent or grant publish access.
      </p>
      <label>
        Public repository
        <select
          className={formStyles.select}
          value={selected}
          disabled={busy || frozen}
          onChange={(event) => {
            setSelected(event.target.value)
            setConfirmed(false)
          }}
        >
          <option value="">Select a repository</option>
          {rows.map((repo) => (
            <option key={repo.id} value={repo.id}>
              {repo.full_name}
            </option>
          ))}
        </select>
      </label>
      {!busy && rows.length === 0 && (
        <p>
          No eligible public repositories found. Private, archived and disabled repositories are
          excluded.
        </p>
      )}
      {more && (
        <button disabled={busy} onClick={() => void loadMore()}>
          Load more repositories
        </button>
      )}
      <label className={styles.confirm}>
        <input
          type="checkbox"
          checked={confirmed}
          disabled={busy}
          onChange={(event) => setConfirmed(event.target.checked)}
        />
        I confirm this repository for this project. Existing bindings cannot be replaced here.
      </label>
      <button
        className={styles.primary}
        disabled={busy || !selected || !confirmed}
        onClick={() => void link()}
      >
        {busy ? 'Loading…' : frozen ? 'Retry same repository link' : 'Link repository'}
      </button>
      {error && (
        <p role="alert" className={styles.error}>
          {error} <Link to="/login">Reconnect GitHub</Link>
        </p>
      )}
    </section>
  )
}
