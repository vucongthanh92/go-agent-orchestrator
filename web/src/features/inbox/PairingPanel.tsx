import type { FormEvent } from 'react'
import { Link } from 'react-router'
import ui from '../../components/ui.module.css'

type Props = {
  available: boolean
  busy: boolean
  onPair: (event: FormEvent<HTMLFormElement>) => void
  onCheck: () => void
}

export function PairingPanel({ available, busy, onPair, onCheck }: Props) {
  return (
    <div className={ui.grid}>
      <section className={ui.card}>
        <h2>Pair local workspace</h2>
        <p>
          <Link to="/login">Sign in with GitHub</Link> ·{' '}
          <Link to="/settings">Set up or switch project</Link>
        </p>
        <p>
          Use the one-time code issued by your local administrator. It expires after five minutes
          and grants Inbox access for one project.
        </p>
        <form onSubmit={onPair}>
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
          <div className={ui.actions}>
            <button className={ui.primary} disabled={!available || busy}>
              {busy ? 'Working…' : 'Pair browser'}
            </button>
            <button type="button" onClick={onCheck} disabled={busy}>
              Check connection
            </button>
          </div>
        </form>
        <p className={ui.small}>
          No API/provider token is stored in this browser. GitHub owner sign-in is also available
          when configured.
        </p>
      </section>
      <section className={ui.card}>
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
        <p className={ui.small}>
          Paste only the returned one-time pairing code. For organization, project and repository
          setup, use Workspace Management in Settings.
        </p>
      </section>
    </div>
  )
}
