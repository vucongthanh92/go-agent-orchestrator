import { useRef, useState, type FormEvent } from 'react'
import { mutation, workspaceRequest } from './api'
import styles from '../../pages/InboxPage.module.css'

type Props = {
  project: string
  csrf: string
  configured: boolean
  disabled: boolean
  onChanged: () => Promise<void>
}

export function PublishGrant({ project, csrf, configured, disabled, onChanged }: Props) {
  const [installation, setInstallation] = useState('')
  const [confirmed, setConfirmed] = useState(false)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const [verified, setVerified] = useState(false)
  const intent = useRef<{ installation: string; key: string } | null>(null)
  const valid = /^[1-9][0-9]*$/.test(installation) && Number.isSafeInteger(Number(installation))

  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    if (!valid || !confirmed || busy || disabled) return
    if (intent.current?.installation !== installation) {
      intent.current = { installation, key: crypto.randomUUID() }
    }
    setBusy(true)
    setError('')
    setVerified(false)
    try {
      await workspaceRequest(
        `workspace/projects/${project}/publish-grant`,
        mutation(csrf, { installation_id: Number(installation) }, intent.current.key),
      )
      setVerified(true)
      setInstallation('')
      setConfirmed(false)
      intent.current = null
      await onChanged()
    } catch {
      setError(
        'Publish grant could not be confirmed. Check the app installation and repository access.',
      )
    } finally {
      setBusy(false)
    }
  }

  return (
    <section className={styles.card}>
      <h2>GitHub publish grant</h2>
      <p>
        {configured ? 'A grant is saved for this project.' : 'No grant is saved for this project.'}
      </p>
      <form onSubmit={(event) => void submit(event)}>
        <label>
          Publish app installation ID
          <input
            inputMode="numeric"
            value={installation}
            disabled={busy || disabled}
            onChange={(event) => {
              setInstallation(event.target.value)
              setConfirmed(false)
              setVerified(false)
            }}
          />
        </label>
        <label className={styles.confirm}>
          <input
            type="checkbox"
            checked={confirmed}
            disabled={busy || disabled}
            onChange={(event) => setConfirmed(event.target.checked)}
          />
          Confirm this grant for the linked repository
        </label>
        <button className={styles.primary} disabled={!confirmed || !valid || busy || disabled}>
          {busy ? 'Verifying…' : 'Verify and save grant'}
        </button>
      </form>
      {verified && (
        <p role="status">Publish grant verified. Future publication requires approval.</p>
      )}
      {error && (
        <p role="alert" className={styles.error}>
          {error}
        </p>
      )}
    </section>
  )
}
