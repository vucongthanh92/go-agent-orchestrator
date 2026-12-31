import { useState } from 'react'
import { Link, useLocation, useNavigate } from 'react-router'
import { StatusBadge } from '../components/StatusBadge'
import { useExecutionProfile } from '../features/session/projectQueries'
import { useOwnerWorkspace } from '../features/session/useOwnerWorkspace'
import type { Project } from '../features/onboarding/api'
import styles from './AppShell.module.css'
import ui from '../components/ui.module.css'

// The server accepts only an active project with a linked repository.
function blocked(project: Project) {
  if (project.archived_at) return ' (archived)'
  if (!project.repository_id) return ' (no repository)'
  return project.enabled ? '' : ' (disabled)'
}

export function TopBar() {
  const { query, session, workspace, activeProject, activate } = useOwnerWorkspace()
  const profile = useExecutionProfile(
    activeProject && !blocked(activeProject) ? activeProject.id : undefined,
  )
  const navigate = useNavigate()
  const { pathname, search } = useLocation()
  const [pending, setPending] = useState('')
  const [error, setError] = useState('')

  async function switchProject(id: string) {
    if (!session || !id) return
    setPending(id)
    setError('')
    try {
      await activate(session.csrf_token, id)
      // A detail page belongs to the previous project, so return to its list.
      const [, section, detail] = pathname.split('/')
      // The Workspace selection in the URL belongs to the previous project too.
      const params = new URLSearchParams(detail ? '' : search)
      params.delete('manage')
      params.delete('org')
      navigate(
        { pathname: `/${section}`, search: params.toString() },
        { replace: true, state: { project: id } },
      )
    } catch {
      setError('Project switch not confirmed. Refresh before continuing.')
    } finally {
      setPending('')
    }
  }

  const branch = profile.data?.profile.target_branch
  return (
    <header className={styles.topbar}>
      {session ? (
        <>
          <label className={styles.project}>
            <span>Active project</span>
            <select
              value={pending || activeProject?.id || ''}
              disabled={pending !== ''}
              onChange={(event) => void switchProject(event.target.value)}
            >
              <option value="" disabled>
                No project selected
              </option>
              {workspace.organizations.map((org) => (
                <optgroup key={org.id} label={org.name}>
                  {workspace.projects
                    .filter((row) => row.org_id === org.id)
                    .map((row) => (
                      <option key={row.id} value={row.id} disabled={blocked(row) !== ''}>
                        {(row.name || row.id) + blocked(row)}
                      </option>
                    ))}
                </optgroup>
              ))}
            </select>
          </label>
          {activeProject?.repository && (
            <span className={styles.repository}>
              <a href={activeProject.repository} target="_blank" rel="noreferrer">
                {activeProject.repository.replace('https://github.com/', '')}
              </a>
              {branch && <code className={ui.chip}>{branch}</code>}
            </span>
          )}
          {pending && <span role="status">Switching project…</span>}
          {error && (
            <span role="alert" className={styles.topError}>
              {error}
            </span>
          )}
        </>
      ) : (
        <span className={styles.repository}>
          {query.isPending ? 'Checking session…' : 'No project selected'}
        </span>
      )}
      <div className={styles.owner}>
        {session ? (
          <>
            <span className={styles.avatar} aria-hidden="true">
              {session.display_name.slice(0, 1).toUpperCase()}
            </span>
            <Link className={styles.ownerName} to="/settings?tab=security">
              {session.display_name}
            </Link>
          </>
        ) : (
          !query.isPending && <Link to="/login">Sign in</Link>
        )}
        {query.isError ? (
          <StatusBadge tone="danger" label="Workspace API unavailable" />
        ) : session ? (
          <StatusBadge tone="success" label="Connected" />
        ) : (
          <StatusBadge tone="neutral" label={query.isPending ? 'Connecting' : 'Signed out'} />
        )}
      </div>
    </header>
  )
}
