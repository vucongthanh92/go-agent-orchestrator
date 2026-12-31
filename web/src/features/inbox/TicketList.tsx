import { useState } from 'react'
import { StatusBadge, type Tone } from '../../components/StatusBadge'
import { runView } from '../records/states'
import { providerName, ticketStatus, type InboxItem, type Source, type TicketStatus } from './api'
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

const tabs: { id: TicketStatus | ''; label: string }[] = [
  { id: '', label: 'All tickets' },
  { id: 'new', label: 'New' },
  { id: 'sync', label: 'Needs reconciliation' },
  { id: 'created', label: 'Task created' },
]

function badge(item: InboxItem): { tone: Tone; label: string } {
  const status = ticketStatus(item)
  if (status === 'sync') return { tone: 'attention', label: 'Needs reconciliation' }
  if (status === 'new') return { tone: 'neutral', label: 'New' }
  const run = runView({ run_id: '', state: item.task_state ?? 'Unknown', stop_reason: null })
  return { tone: run.tone, label: `Task: ${run.label}` }
}

export function TicketList({ items, sources, selected, busy, onSelect, onLoadMore }: Props) {
  const [search, setSearch] = useState('')
  const [source, setSource] = useState('')
  const [status, setStatus] = useState<TicketStatus | ''>('')
  const provider = (item: InboxItem) => sources.find((row) => row.id === item.source_id)?.provider
  const inTab = (item: InboxItem, tab: TicketStatus | '') => !tab || ticketStatus(item) === tab
  const visible = items.filter(
    (item) =>
      (!source || provider(item) === source) &&
      inTab(item, status) &&
      `${item.snapshot.key} ${item.snapshot.title}`.toLowerCase().includes(search.toLowerCase()),
  )
  return (
    <section className={ui.card}>
      <h2>External tickets</h2>
      <div className={ui.filters}>
        <div className={ui.segments} role="group" aria-label="Filter tickets by state">
          {tabs.map((tab) => (
            <button key={tab.id} aria-pressed={status === tab.id} onClick={() => setStatus(tab.id)}>
              {tab.label} ({items.filter((item) => inTab(item, tab.id)).length})
            </button>
          ))}
        </div>
        <label className={styles.search}>
          Search tickets
          <input
            type="search"
            placeholder="Ticket ID or title"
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
      </div>
      {visible.length === 0 ? (
        <p>
          {items.length === 0
            ? 'No tickets received yet. Sync a source or start forwarding, then refresh.'
            : 'No loaded ticket matches these filters.'}
        </p>
      ) : (
        <div className={ui.tableWrap}>
          <table className={ui.table}>
            <thead>
              <tr>
                <th scope="col">External ticket</th>
                <th scope="col">Source</th>
                <th scope="col">Intake state</th>
              </tr>
            </thead>
            <tbody>
              {visible.map((item) => (
                <tr key={item.id} className={selected === item.id ? styles.selected : undefined}>
                  <th scope="row">
                    <button
                      className={styles.ticket}
                      aria-pressed={selected === item.id}
                      onClick={() => onSelect(item.id)}
                    >
                      {item.snapshot.key} · {item.snapshot.title}
                    </button>
                    <small>
                      {item.snapshot.state}, updated {new Date(item.updated_at).toLocaleString()}
                    </small>
                  </th>
                  <td data-label="Source">{providerName(provider(item))}</td>
                  <td data-label="Intake state">
                    <StatusBadge {...badge(item)} />
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
      <p className={ui.small}>
        Showing {visible.length} of {items.length} loaded tickets.{' '}
        {onLoadMore && (
          <button onClick={onLoadMore} disabled={busy}>
            Load more tickets
          </button>
        )}
      </p>
    </section>
  )
}
