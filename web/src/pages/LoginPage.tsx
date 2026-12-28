import { useEffect, useState, type FormEvent } from 'react'
import { Link, useSearchParams } from 'react-router'
import { workspaceRequest, WorkspaceError, type LoginStatus } from '../features/onboarding/api'
import styles from './InboxPage.module.css'

export function LoginPage() {
  const [status, setStatus] = useState<LoginStatus | null>(null)
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)
  const [query] = useSearchParams()
  useEffect(() => {
    let mounted = true
    void workspaceRequest<LoginStatus>('auth/github')
      .then((value) => {
        if (mounted) setStatus(value)
      })
      .catch(() => {
        if (mounted)
          setError(
            'GitHub sign-in is not configured or the local API is unavailable. See docs/github-login.md.',
          )
      })
    return () => {
      mounted = false
    }
  }, [])
  async function signIn(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    const form = event.currentTarget
    const setup = String(new FormData(form).get('setup') ?? '').trim()
    form.reset()
    setBusy(true)
    setError('')
    try {
      const result = await workspaceRequest<{ authorize_url: string }>('auth/github/start', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ setup_code: setup }),
      })
      const target = new URL(result.authorize_url)
      if (target.origin !== 'https://github.com' || target.pathname !== '/login/oauth/authorize')
        throw new Error('Unexpected authorization destination')
      window.location.assign(target.href)
    } catch (e) {
      setError(
        e instanceof WorkspaceError ? e.message : 'Sign-in could not start. Check the local API.',
      )
      setBusy(false)
    }
  }
  return (
    <section className={styles.page}>
      <p className={styles.eyebrow}>LOCAL OWNER · GITHUB SIGN-IN</p>
      <h1>Your workspace starts here</h1>
      <p className={styles.intro}>
        Sign in as this installation’s owner, then organize projects and connect public GitHub
        repositories.
      </p>
      {query.has('result') && (
        <p role="alert" className={styles.error}>
          Sign-in was denied, expired or could not be verified. Start a fresh sign-in; do not reload
          the callback URL.
        </p>
      )}
      {error && (
        <p role="alert" className={styles.error}>
          {error}
        </p>
      )}
      <section className={styles.card}>
        {status?.session && (
          <>
            <h2>Welcome, {status.session.display_name}</h2>
            <Link to="/onboarding">Manage organizations and projects</Link>
          </>
        )}
        <>
          <h2>{status?.session ? 'Reconnect GitHub' : 'Continue with GitHub'}</h2>
          <p>
            Requests read:user only. Email, private repositories and publishing permissions are not
            requested. The browser never receives the provider token.
          </p>
          <form onSubmit={(event) => void signIn(event)}>
            {status?.setup_required && (
              <label>
                First-owner setup code
                <input
                  name="setup"
                  type="password"
                  autoComplete="off"
                  required
                  minLength={48}
                  maxLength={48}
                  disabled={busy}
                />
              </label>
            )}
            {status?.setup_required && (
              <p>
                On your machine, run <code>go run ./cmd/owner-setup</code>. The one-time code
                expires after ten minutes. Existing users require explicit --existing-user linking.
              </p>
            )}
            <button className={styles.primary} disabled={!status || busy}>
              {busy ? 'Opening GitHub…' : 'Sign in with GitHub'}
            </button>
          </form>
        </>
      </section>
      <p>
        <Link to="/inbox">Use existing project pairing instead</Link>
      </p>
    </section>
  )
}
