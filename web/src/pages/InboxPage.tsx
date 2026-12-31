import { Link, useLocation } from 'react-router'
import { useCallback, useEffect, useState, type FormEvent } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import {
  InboxError,
  inboxRequest,
  ticketStatus,
  type InboxItem,
  type LocalSession,
  type Receipt,
  type Source,
  type TicketStatus,
} from '../features/inbox/api'
import { PairingPanel } from '../features/inbox/PairingPanel'
import { SourceList } from '../features/inbox/SourceList'
import { SyncSources } from '../features/inbox/SyncSources'
import { TicketList } from '../features/inbox/TicketList'
import { TicketReview } from '../features/inbox/TicketReview'
import { Metrics } from '../components/Metrics'
import { PageHeader } from '../components/PageHeader'
import { StatusBadge } from '../components/StatusBadge'
import styles from '../features/inbox/Inbox.module.css'
import ui from '../components/ui.module.css'

type Intent = { key: string; revision: string; base: string }
// A project switch in the top bar remounts the Inbox, so nothing from the previous
// project stays on screen.
export function InboxPage() {
  const { state } = useLocation() as { state: { project?: string } | null }
  return <ProjectInbox key={state?.project ?? ''} />
}

function ProjectInbox() {
  const client = useQueryClient()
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
      setNotice('Project-scoped local session. Receiving an issue never starts an agent.')
    } catch (e) {
      setFresh(false)
      if (e instanceof InboxError && e.status === 409) {
        clear()
        setAvailable(false)
        setError('Select a linked project in Workspace to open its Inbox.')
        setNotice('Choose a project first.')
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
          setNotice('Project-scoped local session. Receiving an issue never starts an agent.')
      })
      .catch((e: unknown) => {
        if (!mounted) return
        setFresh(false)
        if (e instanceof InboxError && e.status === 409) {
          clear()
          setAvailable(false)
          setError('Select a linked project in Workspace to open its Inbox.')
          setNotice('Choose a project first.')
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
      setNotice('Project-scoped local session. Receiving an issue never starts an agent.')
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
      void client.invalidateQueries({ queryKey: ['project', session.project_id] })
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
  const count = (status: TicketStatus) =>
    `${items.filter((item) => ticketStatus(item) === status).length}${next ? '+' : ''}`
  return (
    <section className={ui.page}>
      <PageHeader
        title="Inbox"
        actions={
          <>
            <StatusBadge
              tone={session ? (fresh ? 'success' : 'attention') : 'neutral'}
              label={session ? (fresh ? 'Local Inbox loaded' : 'Refresh required') : 'Not paired'}
            />
            {session && (
              <>
                <Link className={ui.button} to="/workspace?tab=connections">
                  Manage sources
                </Link>
                <button onClick={() => void refresh()} disabled={busy}>
                  Refresh Inbox
                </button>
                <button onClick={() => void disconnect()} disabled={busy}>
                  Disconnect
                </button>
                <SyncSources project={session.project_id} />
              </>
            )}
          </>
        }
      >
        External tickets from GitHub Issues and Jira. Receiving a ticket never creates a task or
        starts an agent.
      </PageHeader>
      {error && (
        <p role="alert" className={ui.error}>
          {error}
        </p>
      )}
      {!session ? (
        <>
          <p role="status" className={ui.notice}>
            {notice}
          </p>
          <PairingPanel
            available={available}
            busy={busy}
            onPair={(event) => void pair(event)}
            onCheck={() => {
              setBusy(true)
              setError('')
              void check()
            }}
          />
        </>
      ) : (
        <>
          <p role="status" className={styles.scope}>
            <strong>{session.organization}</strong>
            <span>{session.repository}</span>
            <span>
              Paired as {session.display_name} · project {session.project_id}
            </span>
          </p>
          <Metrics
            items={[
              { label: 'New tickets', value: count('new'), note: 'No task yet' },
              {
                label: 'Needs reconciliation',
                value: count('sync'),
                note: 'Conflicting revisions',
              },
              { label: 'Tickets with a task', value: count('created'), note: 'One task each' },
              { label: 'Sources', value: String(sources.length), note: 'Registered receivers' },
            ]}
          />
          <div className={ui.split}>
            <TicketList
              items={items}
              sources={sources}
              selected={selected}
              busy={busy}
              onSelect={(id) => {
                setSelected(id)
                setBase('')
                setConfirmed(false)
                setReceipt(null)
                setError('')
              }}
              onLoadMore={next ? () => void refresh(next, true) : undefined}
            />
            <div>
              <TicketReview
                item={active}
                source={sources.find((source) => source.id === active?.source_id)}
                receipt={receipt}
                base={retry ? retry.base : base}
                retrying={Boolean(retry)}
                confirmed={confirmed}
                busy={busy}
                fresh={fresh}
                onBase={(value) => {
                  setBase(value)
                  setConfirmed(false)
                }}
                onConfirm={setConfirmed}
                onCreate={() => void create()}
              />
              <SourceList
                sources={sources}
                repository={session.repository}
                project={session.project_id}
              />
            </div>
          </div>
        </>
      )}
    </section>
  )
}
