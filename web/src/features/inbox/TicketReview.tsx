import { Link } from 'react-router'
import { CopyValue } from '../../components/CopyValue'
import { StatusBadge } from '../../components/StatusBadge'
import { providerName, type InboxItem, type Receipt, type Source } from './api'
import styles from './Inbox.module.css'
import ui from '../../components/ui.module.css'

type Props = {
  item: InboxItem | undefined
  source: Source | undefined
  receipt: Receipt | null
  base: string
  retrying: boolean
  confirmed: boolean
  busy: boolean
  fresh: boolean
  onBase: (value: string) => void
  onConfirm: (value: boolean) => void
  onCreate: () => void
}

export function TicketReview({ item, source, receipt, ...form }: Props) {
  if (!item)
    return (
      <section className={ui.card}>
        <h2>Selected ticket</h2>
        <p>Select a ticket to read its description and create a task from it.</p>
      </section>
    )
  return (
    <section className={ui.card}>
      <h2>Selected ticket</h2>
      <h3>{item.snapshot.title}</h3>
      <p>
        <a href={item.snapshot.url} target="_blank" rel="noreferrer">
          View source ticket
        </a>
      </p>
      <dl className={ui.facts}>
        <dt>Source</dt>
        <dd>
          {providerName(source?.provider)}, {item.snapshot.key}
        </dd>
        <dt>Updated</dt>
        <dd>{new Date(item.updated_at).toLocaleString()}</dd>
        <dt>Source revision</dt>
        <dd>
          <CopyValue value={item.revision} label="source revision" />
        </dd>
      </dl>
      <pre className={styles.body}>{item.snapshot.body || 'No description provided.'}</pre>
      {item.task_id ? (
        <CreatedTask item={item} />
      ) : item.needs_sync ? (
        <p className={ui.warning}>
          Conflicting source revisions need reconciliation before a task can be created.
        </p>
      ) : (
        <CreateTaskForm {...form} />
      )}
      {receipt && (
        <p role="status">
          Task intake confirmed: {receipt.task_id} · {receipt.state}
        </p>
      )}
    </section>
  )
}

function CreatedTask({ item }: { item: InboxItem }) {
  return (
    <div role="status" className={styles.result}>
      <strong>Task already created · {item.task_state}</strong>
      <p>
        <Link to={`/tasks/${item.task_id}`}>Task {item.task_id}</Link>
      </p>
      <p>
        <Link to={`/runs/${item.run_id}`}>Run {item.run_id}</Link>
      </p>
      <p>Later ticket edits do not change the accepted task.</p>
      {item.accepted_revision && item.accepted_revision !== item.revision && (
        <>
          <StatusBadge tone="attention" label="Ticket has newer content" />
          <p>
            The task keeps source revision <code>{item.accepted_revision}</code>.
          </p>
        </>
      )}
    </div>
  )
}

type FormProps = Omit<Props, 'item' | 'source' | 'receipt'>

function CreateTaskForm(props: FormProps) {
  const { base, retrying, confirmed, busy, fresh, onBase, onConfirm, onCreate } = props
  const validBase = /^([a-f0-9]{40}|[a-f0-9]{64})$/i.test(base)
  return (
    <>
      <button disabled>Plan ticket</button>
      <p className={ui.small}>
        Planning would split this ticket into several tasks for your review. The server cannot do
        that yet, so one ticket becomes one task.
      </p>
      <h3>Create one task</h3>
      <label>
        Immutable base SHA
        <input
          className={ui.mono}
          value={base}
          disabled={busy || retrying}
          onChange={(event) => onBase(event.target.value)}
          placeholder="40 or 64 hexadecimal characters"
        />
      </label>
      <p className={ui.small}>
        Copy a full commit SHA from the target branch. There is no commit list in the API yet.
      </p>
      <label className={ui.confirm}>
        <input
          type="checkbox"
          checked={confirmed}
          disabled={busy || !fresh}
          onChange={(event) => onConfirm(event.target.checked)}
        />
        I reviewed this ticket, project and base commit. Create one queued task.
      </label>
      <button
        className={ui.primary}
        onClick={onCreate}
        disabled={busy || !fresh || !confirmed || !(retrying || validBase)}
      >
        {busy ? 'Submitting…' : retrying ? 'Retry same task request' : 'Create queued task'}
      </button>
      <p className={ui.small}>
        The server also queues the first run for this task. It does not approve anything or publish,
        and an agent starts only if a runner is enabled.
      </p>
    </>
  )
}
