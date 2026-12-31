import { useEffect, useRef, useState, type FormEvent } from 'react'
import { mutation, WorkspaceError, workspaceRequest } from './api'
import styles from '../../components/ui.module.css'

type Settings = {
  verifier_image?: string
  go_version: string
  module_dir: string
  checks: string[][]
  allowed_paths: string[]
  denied_paths: string[]
  limits: {
    max_files: number
    max_bytes: number
    check_timeout_seconds: number
    memory_mb: number
    processes: number
    max_repairs: number
  }
}
export type SavedProfile = {
  configured: boolean
  revision: number
  profile: Settings & { repository_id: number; target_branch: string }
}
type Form = {
  verifierImage: string
  goVersion: string
  moduleDir: string
  checks: string
  allowed: string
  denied: string
}
type Props = { project: string; csrf: string; disabled: boolean; onSaved?: () => void }

const lines = (text: string) =>
  text
    .split('\n')
    .map((line) => line.trim())
    .filter(Boolean)

function toForm(profile: Settings): Form {
  return {
    verifierImage: profile.verifier_image ?? '',
    goVersion: profile.go_version,
    moduleDir: profile.module_dir,
    checks: profile.checks.map((argv) => argv.join(' ')).join('\n'),
    allowed: profile.allowed_paths.join('\n'),
    denied: profile.denied_paths.join('\n'),
  }
}

export function ExecutionProfile({ project, csrf, disabled, onSaved }: Props) {
  const path = `workspace/projects/${project}/execution-profile`
  const [saved, setSaved] = useState<SavedProfile | null>(null)
  const [form, setForm] = useState<Form | null>(null)
  const [confirmed, setConfirmed] = useState(false)
  const [busy, setBusy] = useState(true)
  const [message, setMessage] = useState('')
  const [error, setError] = useState('')
  const request = useRef<{ body: string; key: string } | null>(null)

  function show(result: SavedProfile) {
    setSaved(result)
    setForm(toForm(result.profile))
    setConfirmed(false)
  }

  useEffect(() => {
    let mounted = true
    void workspaceRequest<SavedProfile>(path)
      .then((result) => {
        if (mounted) show(result)
      })
      .catch(() => {
        if (mounted) setError('Execution profile could not be loaded. Reload Workspace.')
      })
      .finally(() => {
        if (mounted) setBusy(false)
      })
    return () => {
      mounted = false
    }
  }, [path])

  function change(field: keyof Form, value: string) {
    setForm((current) => current && { ...current, [field]: value })
    setConfirmed(false)
    setMessage('')
  }

  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    if (!saved || !form || !confirmed || busy || disabled) return
    const payload = {
      expected_revision: saved.revision,
      settings: {
        ...(form.verifierImage.trim() && { verifier_image: form.verifierImage.trim() }),
        go_version: form.goVersion.trim(),
        module_dir: form.moduleDir.trim(),
        checks: lines(form.checks).map((line) => line.split(/\s+/)),
        allowed_paths: lines(form.allowed),
        denied_paths: lines(form.denied),
        limits: saved.profile.limits,
      },
    }
    const body = JSON.stringify(payload)
    if (request.current?.body !== body) request.current = { body, key: crypto.randomUUID() }
    setBusy(true)
    setError('')
    setMessage('')
    try {
      show(await workspaceRequest<SavedProfile>(path, mutation(csrf, payload, request.current.key)))
      request.current = null
      setMessage('Execution profile saved. New tasks use it.')
      onSaved?.()
    } catch (caught) {
      const status = caught instanceof WorkspaceError ? caught.status : 0
      setError(
        status === 422 && caught instanceof WorkspaceError && caught.detail
          ? caught.detail
          : status === 409
            ? 'Project settings changed or a publication is in progress. Reload Workspace before saving.'
            : 'The save could not be confirmed. Retry the same profile.',
      )
    } finally {
      setBusy(false)
    }
  }

  const locked = busy || disabled
  const limits = saved?.profile.limits
  return (
    <section className={styles.card}>
      <h2>Execution profile</h2>
      <p>
        {!saved
          ? 'Loading the saved profile…'
          : saved.configured
            ? `Saved as policy revision ${saved.revision} for branch ${saved.profile.target_branch}.`
            : 'Not configured. Tasks stay in handoff mode until you save a profile.'}
      </p>
      {form && (
        <form onSubmit={(event) => void submit(event)}>
          <label>
            Go version
            <input
              value={form.goVersion}
              disabled={locked}
              onChange={(event) => change('goVersion', event.target.value)}
            />
          </label>
          <label>
            Verifier image ID
            <input
              value={form.verifierImage}
              disabled={locked}
              placeholder="sha256:…"
              onChange={(event) => change('verifierImage', event.target.value)}
            />
          </label>
          <label>
            Module directory
            <input
              value={form.moduleDir}
              disabled={locked}
              onChange={(event) => change('moduleDir', event.target.value)}
            />
          </label>
          <label>
            Checks, one command per line
            <textarea
              rows={4}
              value={form.checks}
              disabled={locked}
              onChange={(event) => change('checks', event.target.value)}
            />
          </label>
          <label>
            Allowed paths, one per line
            <textarea
              rows={3}
              value={form.allowed}
              disabled={locked}
              onChange={(event) => change('allowed', event.target.value)}
            />
          </label>
          <label>
            Denied paths, one per line
            <textarea
              rows={3}
              value={form.denied}
              disabled={locked}
              onChange={(event) => change('denied', event.target.value)}
            />
          </label>
          {limits && (
            <p>
              Limits: {limits.check_timeout_seconds} seconds and {limits.memory_mb} MB per check,{' '}
              {limits.max_files} files, {limits.max_repairs} repair attempts.
            </p>
          )}
          <label className={styles.confirm}>
            <input
              type="checkbox"
              checked={confirmed}
              disabled={locked}
              onChange={(event) => setConfirmed(event.target.checked)}
            />
            Approve this profile. Unfinished runs in this project stop if it changed.
          </label>
          <button className={styles.primary} disabled={!confirmed || locked}>
            {busy ? 'Saving…' : 'Save execution profile'}
          </button>
        </form>
      )}
      {message && <p role="status">{message}</p>}
      {error && (
        <p role="alert" className={styles.error}>
          {error}
        </p>
      )}
    </section>
  )
}
