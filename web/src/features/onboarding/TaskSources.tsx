import { useEffect, useRef, useState } from 'react'
import { StatusBadge } from '../../components/StatusBadge'
import { mutation, workspaceRequest } from './api'
import styles from '../../components/ui.module.css'

type Provider = 'github' | 'jira'
type Connection = {
  provider: Provider
  cloud_id?: string
  external_id: number
  available: boolean
  checked_at: string
}
type SyncStatus = {
  provider: Provider
  periodic: boolean
  pending: boolean
  running: boolean
  last_result: '' | 'progress' | 'complete' | 'unavailable'
  last_checked_at: string | null
}
export type SourceStatus = {
  connections: Connection[]
  jira_configured: boolean
  sync_enabled: boolean
  sync: SyncStatus[] | null
}
type Props = { project: string; csrf: string; disabled: boolean; onChanged?: () => void }
type Pending = { provider: Provider; payload: Record<string, string | number>; key: string }

const providers: { id: Provider; label: string }[] = [
  { id: 'github', label: 'GitHub Issues' },
  { id: 'jira', label: 'Jira Cloud' },
]

export function TaskSources({ project, csrf, disabled, onChanged }: Props) {
  const path = `workspace/projects/${project}/task-sources`
  const [status, setStatus] = useState<SourceStatus | null>(null)
  const [busy, setBusy] = useState(true)
  const [error, setError] = useState('')
  const [cloud, setCloud] = useState('')
  const [external, setExternal] = useState('')
  const pending = useRef<Pending | null>(null)
  const jiraProject = Number(external)
  const validJira = cloud.trim() !== '' && Number.isSafeInteger(jiraProject) && jiraProject > 0

  useEffect(() => {
    let mounted = true
    void workspaceRequest<SourceStatus>(path)
      .then((result) => {
        if (!mounted) return
        setStatus(result)
        const jira = result.connections.find((row) => row.provider === 'jira')
        if (jira) {
          setCloud(jira.cloud_id ?? '')
          setExternal(String(jira.external_id))
        }
      })
      .catch(() => {
        if (mounted) setError('Source status could not be loaded.')
      })
      .finally(() => {
        if (mounted) setBusy(false)
      })
    return () => {
      mounted = false
    }
  }, [path])

  const syncEnabled = status?.sync_enabled ?? false
  useEffect(() => {
    if (!syncEnabled || busy) return
    let mounted = true
    const timer = window.setInterval(() => {
      void workspaceRequest<SourceStatus>(path)
        .then((result) => {
          if (mounted) setStatus(result)
        })
        .catch(() => {
          if (mounted) setError('Source status could not be refreshed.')
        })
    }, 5000)
    return () => {
      mounted = false
      window.clearInterval(timer)
    }
  }, [path, syncEnabled, busy])

  async function sync(provider: Provider, payload: { run: true } | { periodic: boolean }) {
    setBusy(true)
    setError('')
    try {
      await workspaceRequest(`${path}/${provider}/sync`, mutation(csrf, payload))
      setStatus(await workspaceRequest<SourceStatus>(path))
    } catch {
      setError('Sync request could not be confirmed. Reload Workspace to see its status.')
    } finally {
      setBusy(false)
    }
  }

  async function submit(provider: Provider, check: boolean) {
    setBusy(true)
    setError('')
    let submitted = false
    try {
      if (check) {
        await workspaceRequest(`${path}/${provider}/check`, mutation(csrf, {}))
      } else {
        const payload: Pending['payload'] =
          provider === 'jira' ? { cloud_id: cloud.trim(), jira_project_id: jiraProject } : {}
        let request = pending.current
        if (
          request?.provider !== provider ||
          JSON.stringify(request.payload) !== JSON.stringify(payload)
        ) {
          request = { provider, payload, key: crypto.randomUUID() }
          pending.current = request
        }
        await workspaceRequest(`${path}/${provider}`, mutation(csrf, payload, request.key))
        pending.current = null
      }
      submitted = true
      setStatus(await workspaceRequest<SourceStatus>(path))
      onChanged?.()
    } catch {
      setError(
        submitted
          ? 'The source was checked. Reload Workspace to see its status.'
          : 'The connection could not be verified. Check the source configuration and access.',
      )
    } finally {
      setBusy(false)
    }
  }

  return (
    <section className={styles.card}>
      <h2>Task sources</h2>
      {status &&
        providers.map(({ id, label }) => {
          const connection = status.connections.find((row) => row.provider === id)
          const syncStatus = status.sync?.find((row) => row.provider === id)
          const canConfigure = id === 'github' || (status.jira_configured && validJira)
          return (
            <section key={id}>
              <h3>{label}</h3>
              <p>
                <StatusBadge
                  tone={!connection ? 'neutral' : connection.available ? 'success' : 'danger'}
                  label={
                    !connection
                      ? 'Not configured'
                      : connection.available
                        ? 'Verified'
                        : 'Unavailable'
                  }
                />
                {connection && ` Last checked ${new Date(connection.checked_at).toLocaleString()}`}
              </p>
              {id === 'jira' && status.jira_configured && (
                <>
                  <label>
                    Jira Cloud ID
                    <input
                      value={cloud}
                      disabled={busy || disabled}
                      onChange={(event) => setCloud(event.target.value)}
                    />
                  </label>
                  <label>
                    Jira project ID
                    <input
                      inputMode="numeric"
                      value={external}
                      disabled={busy || disabled}
                      onChange={(event) => setExternal(event.target.value)}
                    />
                  </label>
                </>
              )}
              {id === 'jira' && !status.jira_configured && (
                <p>Configure Jira credentials on the appliance to connect a project.</p>
              )}
              <div className={styles.actions}>
                {(!connection || id === 'jira') && (
                  <button
                    type="button"
                    disabled={busy || disabled || !canConfigure}
                    onClick={() => void submit(id, false)}
                  >
                    {connection ? `Save ${label} connection` : `Connect ${label}`}
                  </button>
                )}
                {connection && (
                  <button
                    type="button"
                    disabled={busy || disabled}
                    onClick={() => void submit(id, true)}
                  >
                    {`Recheck ${label}`}
                  </button>
                )}
                {connection && syncEnabled && (
                  <button
                    type="button"
                    disabled={busy || disabled || syncStatus?.running || syncStatus?.pending}
                    onClick={() => void sync(id, { run: true })}
                  >
                    {`Sync ${label} now`}
                  </button>
                )}
              </div>
              {connection && syncEnabled && (
                <>
                  <label className={styles.confirm}>
                    <input
                      type="checkbox"
                      checked={syncStatus?.periodic ?? false}
                      disabled={busy || disabled}
                      onChange={(event) => void sync(id, { periodic: event.target.checked })}
                    />
                    {`Sync ${label} periodically`}
                  </label>
                  {syncStatus && (
                    <p role="status">
                      {syncStatus.running
                        ? 'Sync running'
                        : syncStatus.last_result === 'unavailable'
                          ? 'Sync unavailable · retry scheduled'
                          : syncStatus.pending
                            ? 'Sync queued'
                            : syncStatus.last_result === 'progress'
                              ? 'Sync checkpoint saved'
                              : syncStatus.last_result === 'complete'
                                ? 'Sync complete'
                                : 'Sync scheduled'}
                      {syncStatus.last_checked_at &&
                        ` · Last attempt ${new Date(syncStatus.last_checked_at).toLocaleString()}`}
                    </p>
                  )}
                </>
              )}
            </section>
          )
        })}
      {busy && <p role="status">Checking source connection…</p>}
      {error && (
        <p role="alert" className={styles.error}>
          {error}
        </p>
      )}
    </section>
  )
}
