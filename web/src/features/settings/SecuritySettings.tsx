import { useState } from 'react'
import { Link, useNavigate } from 'react-router'
import { EmptyState, ErrorState } from '../../components/States'
import { useOwnerWorkspace } from '../session/useOwnerWorkspace'
import ui from '../../components/ui.module.css'

export function SecuritySettings() {
  const { query, session, signOut } = useOwnerWorkspace()
  const navigate = useNavigate()
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')

  if (!session)
    return (
      <EmptyState title={query.isPending ? 'Checking session…' : 'You are signed out'}>
        <p>
          <Link to="/login">Sign in with GitHub</Link>
        </p>
      </EmptyState>
    )

  async function leave(csrf: string) {
    setBusy(true)
    setError('')
    try {
      await signOut(csrf)
      navigate('/login')
    } catch {
      setError('Sign-out was not confirmed. Try again.')
      setBusy(false)
    }
  }

  return (
    <section className={ui.card}>
      <h2>Owner session</h2>
      <dl className={ui.facts}>
        <dt>Signed in as</dt>
        <dd>{session.display_name}</dd>
        <dt>Session ends</dt>
        <dd>
          {session.expires_at ? new Date(session.expires_at).toLocaleString() : 'Unavailable'}
        </dd>
        <dt>GitHub access</dt>
        <dd>
          Profile only. <Link to="/login">Reconnect GitHub</Link>
        </dd>
      </dl>
      <p>Provider tokens and app keys stay on the server. This page never receives them.</p>
      {error && <ErrorState message={error} />}
      <button disabled={busy} onClick={() => void leave(session.csrf_token)}>
        {busy ? 'Signing out…' : 'Sign out'}
      </button>
    </section>
  )
}
