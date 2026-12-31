import { StatusBadge } from '../../components/StatusBadge'
import type { SourceStatus } from '../onboarding/TaskSources'
import { useSourceStatus } from '../session/projectQueries'
import { useOwnerWorkspace } from '../session/useOwnerWorkspace'
import { forwardCommand, providerName, type Source } from './api'
import styles from './Inbox.module.css'
import ui from '../../components/ui.module.css'

type Props = { sources: Source[]; repository: string; project: string }

function syncText(provider: string, status: SourceStatus) {
  const sync = status.sync?.find((row) => row.provider === provider)
  if (!sync) return 'Sync not configured'
  const state = sync.running
    ? 'Sync running'
    : sync.last_result === 'unavailable'
      ? 'Last sync failed, retry scheduled'
      : sync.pending
        ? 'Sync queued'
        : sync.last_result === 'complete'
          ? 'Sync complete'
          : 'Sync scheduled'
  return sync.last_checked_at
    ? `${state}, last attempt ${new Date(sync.last_checked_at).toLocaleString()}`
    : state
}

export function SourceList({ sources, repository, project }: Props) {
  // Sync status belongs to the owner API. A pairing-code session cannot read it.
  const { session } = useOwnerWorkspace()
  const status = useSourceStatus(session ? project : undefined)
  return (
    <section className={ui.card}>
      <h2>Issue sources</h2>
      {sources.length === 0 && (
        <p>
          No sources configured for this project. Configure the trusted receiver before forwarding
          events.
        </p>
      )}
      {sources.map((source) => (
        <article className={styles.source} key={source.id}>
          <div>
            <strong>{providerName(source.provider)}</strong>
            <StatusBadge
              tone={source.enabled ? 'success' : 'neutral'}
              label={source.enabled ? 'Source enabled' : 'Source disabled'}
            />
            <span>
              {source.origin} · external container {source.container_id}
            </span>
            <span>
              {source.deliveries} verified deliveries · Last receipt:{' '}
              {source.last_received ? new Date(source.last_received).toLocaleString() : 'None yet'}
            </span>
            <span>
              {status.data
                ? syncText(source.provider, status.data)
                : status.isLoading
                  ? 'Checking sync status'
                  : 'Sync status unavailable'}
            </span>
          </div>
          <details>
            <summary>Forwarding setup</summary>
            <p>
              {source.provider === 'github'
                ? 'Start the signed receiver with your private source config, then run gh forward locally.'
                : 'Configure this signed Jira Cloud receiver in Jira. GitHub CLI forwarding does not support Jira.'}
            </p>
            <pre>{forwardCommand(source, repository) ?? source.receiver_url}</pre>
            <p className={ui.small}>
              Replace the secret placeholder only in your terminal with this source’s dedicated
              development secret. This page never reads it. Forwarding runs outside the browser;
              receipt history does not prove the process is currently running.
            </p>
          </details>
        </article>
      ))}
    </section>
  )
}
