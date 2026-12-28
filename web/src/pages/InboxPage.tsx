import { Link } from 'react-router'
import { useCallback, useEffect, useState, type FormEvent } from 'react'
import {
  forwardCommand,
  InboxError,
  inboxRequest,
  type InboxItem,
  type LocalSession,
  type Receipt,
  type Source,
} from '../features/inbox/api'
import styles from './InboxPage.module.css'

type Intent = { key: string; revision: string; base: string }
export function InboxPage() {
  const [session, setSession] = useState<LocalSession | null>(null)
  const [available, setAvailable] = useState(false)
  const [sources, setSources] = useState<Source[]>([])
  const [items, setItems] = useState<InboxItem[]>([])
  const [next, setNext] = useState('')
  const [selected, setSelected] = useState('')
  const [base, setBase] = useState('')
  const [confirmed, setConfirmed] = useState(false)
  const [busy, setBusy] = useState(true)
  const [fresh, setFresh] = useState(false)
  const [notice, setNotice] = useState('Checking the local Inbox API…')
  const [error, setError] = useState('')
  const [receipt, setReceipt] = useState<Receipt | null>(null)
  const [intents, setIntents] = useState<Record<string, Intent>>({})
  const active = items.find((item) => item.id === selected)
  const clear = useCallback(() => {
    setSession(null)
    setSources([])
    setItems([])
    setSelected('')
    setReceipt(null)
    setFresh(false)
    setIntents({})
  }, [])
  const load = useCallback(async (cursor = '', append = false) => {
    const [incoming, connection] = await Promise.all([
      inboxRequest<{ items: InboxItem[]; next_cursor: string }>(
        `inbox${cursor ? `?before=${encodeURIComponent(cursor)}` : ''}`,
      ),
      inboxRequest<{ sources: Source[] }>('sources'),
    ])
    setItems((previous) => (append ? [...previous, ...incoming.items] : incoming.items))
    setNext(incoming.next_cursor)
    setSources(connection.sources)
    setFresh(true)
  }, [])
  const check = useCallback(async () => {
    try {
      const current = await inboxRequest<LocalSession>('session')
      setSession(current)
      setAvailable(true)
      await load()
      setNotice('Project-scoped local session. Other workspace screens remain previews.')
    } catch (e) {
      setFresh(false)
      if (e instanceof InboxError && e.status === 409) {
        clear()
        setAvailable(false)
        setError('Select a linked project in Workspace Management to open its Inbox.')
        setNotice('Workspace Management required.')
      } else if (e instanceof InboxError && e.status === 401) {
        clear()
        setAvailable(true)
        setNotice('Pair this browser with your local project.')
      } else {
        setAvailable(false)
        setNotice('Local Inbox API unavailable.')
        setError(
          'Enable the local API below, then check the connection again. No preview data is substituted.',
        )
      }
    } finally {
      setBusy(false)
    }
  }, [clear, load])
  useEffect(() => {
    let mounted = true
    void inboxRequest<LocalSession>('session')
      .then(async (current) => {
        if (!mounted) return
        setSession(current)
        setAvailable(true)
        await load()
        if (mounted)
          setNotice('Project-scoped local session. Other workspace screens remain previews.')
      })
      .catch((e: unknown) => {
        if (!mounted) return
        setFresh(false)
        if (e instanceof InboxError && e.status === 409) {
          clear()
          setAvailable(false)
          setError('Select a linked project in Workspace Management to open its Inbox.')
          setNotice('Workspace Management required.')
        } else if (e instanceof InboxError && e.status === 401) {
          clear()
          setAvailable(true)
          setNotice('Pair this browser with your local project.')
        } else {
          setAvailable(false)
          setNotice('Local Inbox API unavailable.')
          setError(
            'Enable the local API below, then check the connection again. No preview data is substituted.',
          )
        }
      })
      .finally(() => {
        if (mounted) setBusy(false)
      })
    return () => {
      mounted = false
    }
  }, [clear, load])
  async function pair(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    const form = event.currentTarget
    const code = String(new FormData(form).get('code') ?? '').trim()
    form.reset()
    setBusy(true)
    setError('')
    try {
      const current = await inboxRequest<LocalSession>('session', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ code }),
      })
      setSession(current)
      await load()
      setNotice('Project-scoped local session. Other workspace screens remain previews.')
    } catch (e) {
      setFresh(false)
      setError(
        e instanceof InboxError && e.status === 401
          ? 'Code expired, already used, or invalid. Check the connection before issuing another code.'
          : 'Pairing response unavailable. Check the connection to reconcile before trying again.',
      )
    } finally {
      setBusy(false)
    }
  }
  async function refresh(cursor = '', append = false) {
    setBusy(true)
    setError('')
    setConfirmed(false)
    try {
      await load(cursor, append)
    } catch (e) {
      setFresh(false)
      if (e instanceof InboxError && e.status === 401) {
        clear()
        setNotice('Session expired or access revoked. Pair again.')
      } else
        setError(
          'Refresh failed. Showing last loaded data; task creation is blocked until refresh succeeds.',
        )
    } finally {
      setBusy(false)
    }
  }
  async function create() {
    if (!active || !session || !confirmed || !fresh) return
    let intent = intents[active.id]
    if (!intent) {
      intent = { key: crypto.randomUUID(), revision: active.revision, base: base.toLowerCase() }
      setIntents((previous) => ({ ...previous, [active.id]: intent as Intent }))
    }
    setBusy(true)
    setError('')
    try {
      const result = await inboxRequest<Receipt>(`inbox/${active.id}/tasks`, {
        method: 'POST',
        headers: {
          'Content-Type': 'application/json',
          'X-CSRF-Token': session.csrf_token,
          'Idempotency-Key': intent.key,
        },
        body: JSON.stringify({ accepted_revision: intent.revision, base_sha: intent.base }),
      })
      setReceipt(result)
      setConfirmed(false)
      await load()
    } catch (e) {
      setFresh(false)
      setConfirmed(false)
      if (e instanceof InboxError && e.status === 409) {
        setIntents((previous) => {
          const copy = { ...previous }
          delete copy[active.id]
          return copy
        })
        setBase('')
      }
      if (e instanceof InboxError && e.status === 401) {
        clear()
        setNotice('Session expired. Pair again and refresh to reconcile the task.')
      } else
        setError(
          e instanceof InboxError && e.status === 409
            ? e.message
            : 'Task result is unconfirmed. Refresh to reconcile; any retry keeps the same request key and frozen input.',
        )
    } finally {
      setBusy(false)
    }
  }
  async function disconnect() {
    if (!session) return
    setBusy(true)
    setError('')
    try {
      await inboxRequest('logout', {
        method: 'POST',
        headers: { 'X-CSRF-Token': session.csrf_token },
      })
      clear()
      setNotice('Local session disconnected.')
    } catch {
      setError('Disconnect was not confirmed. Check the connection before continuing.')
      setFresh(false)
    } finally {
      setBusy(false)
    }
  }
  const retry = active && intents[active.id]
  const validBase = /^([a-f0-9]{40}|[a-f0-9]{64})$/i.test(base)
  return (
    <section className={styles.page}>
      <div className={styles.heading}>
        <div>
          <p className={styles.eyebrow}>GITHUB FORWARDING · LOCAL INTAKE</p>
          <h1>Issue Inbox</h1>
          <p className={styles.intro}>
            Review incoming requests, then choose what becomes a task. Receiving an event never
            starts an agent.
          </p>
        </div>
        <span className={styles.badge}>
          {session ? (fresh ? 'Local Inbox loaded' : 'Refresh required') : 'Not paired'}
        </span>
      </div>
      <p role="status" className={styles.notice}>
        {notice}
      </p>
      {error && (
        <p role="alert" className={styles.error}>
          {error}
        </p>
      )}
      {!session ? (
        <div className={styles.setup}>
          <section className={styles.card}>
            <p>
              <Link to="/login">Sign in with GitHub</Link> ·{' '}
              <Link to="/">Set up or switch project</Link>
            </p>
            <h2>Pair local workspace</h2>
            <p>
              Use the one-time code issued by your local administrator. It expires after five
              minutes and grants Inbox access for one project.
            </p>
            <form onSubmit={(e) => void pair(e)}>
              <label>
                One-time pairing code
                <input
                  name="code"
                  type="password"
                  autoComplete="off"
                  required
                  minLength={48}
                  maxLength={48}
                  disabled={!available || busy}
                />
              </label>
              <button className={styles.primary} disabled={!available || busy}>
                {busy ? 'Working…' : 'Pair browser'}
              </button>
            </form>
            <button
              className={styles.secondary}
              onClick={() => {
                setBusy(true)
                setError('')
                void check()
              }}
              disabled={busy}
            >
              Check connection
            </button>
            <p className={styles.small}>
              No API/provider token is stored in this browser. GitHub owner sign-in is also
              available when configured.
            </p>
          </section>
          <section className={styles.card}>
            <h2>Enable the local Inbox</h2>
            <ol>
              <li>Apply tracked migrations and use an existing project-lead identity.</li>
              <li>Start the API with the exact browser origin:</li>
            </ol>
            <pre>
              API_AUTH_MODE=team LOCAL_UI_ORIGIN=http://127.0.0.1:8080{`\n`}go run -tags webassets
              ./cmd/api
            </pre>
            <p>
              Set DATABASE_URL privately. Build web assets first. For Vite, use its exact origin
              instead.
            </p>
            <pre>go run ./cmd/ui-pair --project &lt;project-id&gt; --user &lt;lead-user-id&gt;</pre>
            <p className={styles.small}>
              Paste only the returned one-time pairing code. For organization, project and
              repository setup, use Workspace Management.
            </p>
          </section>
        </div>
      ) : (
        <>
          <section className={styles.scope}>
            <div>
              <strong>{session.organization}</strong>
              <p>{session.repository}</p>
              <small>
                Paired as {session.display_name} · project {session.project_id}
              </small>
            </div>
            <div className={styles.actions}>
              <Link to="/">Switch project</Link>
              <button onClick={() => void refresh()} disabled={busy}>
                Refresh Inbox
              </button>
              <button onClick={() => void disconnect()} disabled={busy}>
                Disconnect
              </button>
            </div>
          </section>
          <section className={styles.sources}>
            <h2>Issue sources</h2>
            {sources.length === 0 && (
              <p>
                No sources configured for this project. Configure the trusted receiver before
                forwarding events.
              </p>
            )}
            {sources.map((source) => (
              <article className={styles.source} key={source.id}>
                <div>
                  <strong>{source.provider === 'github' ? 'GitHub Issues' : 'Jira Cloud'}</strong>
                  <span className={styles.badge}>
                    {source.enabled ? 'Source enabled' : 'Source disabled'}
                  </span>
                  <p>
                    {source.origin} · external container {source.container_id}
                  </p>
                  <p>
                    {source.deliveries} verified deliveries · Last receipt:{' '}
                    {source.last_received
                      ? new Date(source.last_received).toLocaleString()
                      : 'None yet'}
                  </p>
                </div>
                <details>
                  <summary>Forwarding setup</summary>
                  <p>
                    {source.provider === 'github'
                      ? 'Start the signed receiver with your private source config, then run gh forward locally.'
                      : 'Configure this signed Jira Cloud receiver in Jira. GitHub CLI forwarding does not support Jira.'}
                  </p>
                  {forwardCommand(source, session.repository) ? (
                    <pre>{forwardCommand(source, session.repository)}</pre>
                  ) : (
                    <pre>{source.receiver_url}</pre>
                  )}
                  <p className={styles.small}>
                    Replace the secret placeholder only in your terminal with this source’s
                    dedicated development secret. This page never reads it. Forwarding runs outside
                    the browser; receipt history does not prove the process is currently running.
                  </p>
                </details>
              </article>
            ))}
          </section>
          <div className={styles.workspace}>
            <section className={styles.card}>
              <h2>Incoming requests</h2>
              <p className={styles.small}>Live project data · {items.length} loaded</p>
              {items.length === 0 && (
                <div className={styles.empty}>
                  No issues received yet. Start forwarding, then refresh.
                </div>
              )}
              <div className={styles.list}>
                {items.map((item) => (
                  <button
                    key={item.id}
                    aria-pressed={selected === item.id}
                    onClick={() => {
                      setSelected(item.id)
                      setBase('')
                      setConfirmed(false)
                      setReceipt(null)
                      setError('')
                    }}
                  >
                    <span>
                      {item.snapshot.key} · {item.snapshot.state}
                    </span>
                    <strong>{item.snapshot.title}</strong>
                    <small>
                      {item.task_id
                        ? `Task created · ${item.task_state}`
                        : item.needs_sync
                          ? 'Needs reconciliation'
                          : 'Ready to review'}
                    </small>
                  </button>
                ))}
              </div>
              {next && (
                <button onClick={() => void refresh(next, true)} disabled={busy}>
                  Load more requests
                </button>
              )}
            </section>
            <section className={styles.card}>
              <h2>Request review</h2>
              {!active ? (
                <p className={styles.empty}>
                  Select an issue to inspect its accepted source and create a task.
                </p>
              ) : (
                <>
                  <h3>{active.snapshot.title}</h3>
                  <p>
                    <a href={active.snapshot.url} target="_blank" rel="noreferrer">
                      Open original issue
                    </a>
                  </p>
                  <pre className={styles.body}>
                    {active.snapshot.body || 'No description provided.'}
                  </pre>
                  <p className={styles.small}>
                    Source revision <code>{active.revision}</code>
                  </p>
                  {active.task_id ? (
                    <div role="status" className={styles.result}>
                      <strong>Task already created · {active.task_state}</strong>
                      <p>Task {active.task_id}</p>
                      <p>Run {active.run_id}</p>
                      <p>Later issue edits do not change the accepted task.</p>
                      {active.accepted_revision && active.accepted_revision !== active.revision && (
                        <p>
                          This issue has newer content. The task keeps source revision{' '}
                          <code>{active.accepted_revision}</code>.
                        </p>
                      )}
                    </div>
                  ) : active.needs_sync ? (
                    <p className={styles.error}>
                      Conflicting source revisions need reconciliation before a task can be created.
                    </p>
                  ) : (
                    <>
                      <label>
                        Immutable base SHA
                        <input
                          value={retry ? retry.base : base}
                          disabled={busy || Boolean(retry)}
                          onChange={(e) => {
                            setBase(e.target.value)
                            setConfirmed(false)
                          }}
                          placeholder="40 or 64 hexadecimal characters"
                        />
                      </label>
                      <label className={styles.confirm}>
                        <input
                          type="checkbox"
                          checked={confirmed}
                          disabled={busy || !fresh}
                          onChange={(e) => setConfirmed(e.target.checked)}
                        />
                        I reviewed this request, project and base commit. Create one queued task.
                      </label>
                      <button
                        className={styles.primary}
                        onClick={() => void create()}
                        disabled={busy || !fresh || !confirmed || !(retry || validBase)}
                      >
                        {busy
                          ? 'Submitting…'
                          : retry
                            ? 'Retry same task request'
                            : 'Create queued task'}
                      </button>
                      <p className={styles.small}>
                        Pairing grants intake only, not agent execution, approvals or publication.
                        Worker execution is configured separately.
                      </p>
                    </>
                  )}
                  {receipt && (
                    <p role="status">
                      Task intake confirmed: {receipt.task_id} · {receipt.state}
                    </p>
                  )}
                </>
              )}
            </section>
          </div>
        </>
      )}
    </section>
  )
}
