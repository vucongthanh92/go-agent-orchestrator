import { useState } from 'react'
import { Icon } from '../../components/Icon'
import { StatusBadge, type Tone } from '../../components/StatusBadge'
import { runView } from '../records/states'
import type { InboxItem, Source } from './api'
import styles from './Inbox.module.css'
import ui from '../../components/ui.module.css'

type Props = {
  items: InboxItem[]
  sources: Source[]
  selected: string
  busy: boolean
  onSelect: (id: string) => void
  onLoadMore?: () => void
}
type Status = 'ready' | 'sync' | 'created'

function itemStatus(item: InboxItem): Status {
  if (item.task_id) return 'created'
  return item.needs_sync ? 'sync' : 'ready'
}

function badge(item: InboxItem): { tone: Tone; label: string } {
  const status = itemStatus(item)
  if (status === 'sync') return { tone: 'attention', label: 'Needs reconciliation' }
  if (status === 'ready') return { tone: 'active', label: 'Ready to review' }
  const run = runView({ run_id: '', state: item.task_state ?? 'Unknown', stop_reason: null })
  return { tone: run.tone, label: `Task: ${run.label}` }
}

export function RequestList({ items, sources, selected, busy, onSelect, onLoadMore }: Props) {
  const [search, setSearch] = useState('')
  const [source, setSource] = useState('')
  const [status, setStatus] = useState('')
  const provider = (item: InboxItem) => sources.find((row) => row.id === item.source_id)?.provider
  const visible = items.filter(
    (item) =>
      (!source || provider(item) === source) &&
      (!status || itemStatus(item) === status) &&
      `${item.snapshot.key} ${item.snapshot.title}`.toLowerCase().includes(search.toLowerCase()),
  )
  return (
    <section className={ui.card}>
      <div className={ui.sectionHeading}>
        <h2>Incoming requests</h2>
        <span className={ui.small}>
          {visible.length} of {items.length} loaded
        </span>
      </div>
      <div className={ui.filters}>
        <label>
          Search requests
          <input
            type="search"
            placeholder="Issue ID or title"
            value={search}
            onChange={(event) => setSearch(event.target.value)}
          />
        </label>
        <label>
          Source
          <select value={source} onChange={(event) => setSource(event.target.value)}>
            <option value="">All sources</option>
            <option value="github">GitHub Issues</option>
            <option value="jira">Jira Cloud</option>
          </select>
        </label>
        <label>
          Status
          <select value={status} onChange={(event) => setStatus(event.target.value)}>
            <option value="">All statuses</option>
            <option value="ready">Ready to review</option>
            <option value="sync">Needs reconciliation</option>
            <option value="created">Task created</option>
          </select>
        </label>
      </div>
      {items.length === 0 ? (
        <p>No issues received yet. Start forwarding, then refresh.</p>
      ) : (
        visible.length === 0 && <p>No loaded request matches these filters.</p>
      )}
      {visible.length > 0 && (
        <div className={styles.list}>
          {visible.map((item) => (
            <button
              key={item.id}
              aria-pressed={selected === item.id}
              onClick={() => onSelect(item.id)}
            >
              <Icon name={provider(item) === 'jira' ? 'jira' : 'issue'} />
              <strong>{item.snapshot.title}</strong>
              <StatusBadge {...badge(item)} />
              <span className={styles.meta}>
                {item.snapshot.key} · {item.snapshot.state} · updated{' '}
                {new Date(item.updated_at).toLocaleString()} · revision{' '}
                <code>{item.revision.slice(0, 8)}</code>
              </span>
            </button>
          ))}
        </div>
      )}
      {onLoadMore && (
        <p>
          <button onClick={onLoadMore} disabled={busy}>
            Load more requests
          </button>
        </p>
      )}
    </section>
  )
}
