import { useCallback, useEffect, useState } from 'react'
import { Link, useNavigate } from 'react-router'
import {
  mutation,
  workspaceRequest,
  type LoginStatus,
  type OwnerSession,
  type Workspace,
} from '../features/onboarding/api'
import { EditName } from '../features/onboarding/EditName'
import { CreateResource } from '../features/onboarding/CreateResource'
import { RepositoryLink } from '../features/onboarding/RepositoryLink'
import styles from './InboxPage.module.css'
import formStyles from '../features/onboarding/onboarding.module.css'

export function WorkspaceManagementPage() {
  const navigate = useNavigate()
  const [session, setSession] = useState<OwnerSession | null>(null)
  const [workspace, setWorkspace] = useState<Workspace>({ organizations: [], projects: [] })
  const [org, setOrg] = useState('')
  const [project, setProject] = useState('')
  const [busy, setBusy] = useState(true)
  const [editing, setEditing] = useState<'organization' | 'project' | null>(null)
  const organization = workspace.organizations.find((row) => row.id === org)
  const [error, setError] = useState('')
  const selected = workspace.projects.find((row) => row.id === project && row.org_id === org)
  const refresh = useCallback(async () => {
    const status = await workspaceRequest<LoginStatus>('auth/github')
    setSession(status.session)
    if (status.session) setWorkspace(await workspaceRequest<Workspace>('onboarding'))
  }, [])
  useEffect(() => {
    let mounted = true
    void workspaceRequest<LoginStatus>('auth/github')
      .then(async (status) => {
        if (!mounted) return
        setSession(status.session)
        if (status.session) {
          const result = await workspaceRequest<Workspace>('onboarding')
          if (mounted) setWorkspace(result)
        }
      })
      .catch(() => {
        if (mounted)
          setError('Local workspace unavailable. Check the API and GitHub configuration.')
      })
      .finally(() => {
        if (mounted) setBusy(false)
      })
    return () => {
      mounted = false
    }
  }, [])
  async function action(run: () => Promise<void>) {
    setBusy(true)
    setError('')
    try {
      await run()
    } catch (e) {
      setError(e instanceof Error ? e.message : 'Request unconfirmed. Refresh before continuing.')
    } finally {
      setBusy(false)
    }
  }
  return (
    <section className={styles.page}>
      <p className={styles.eyebrow}>YOUR WORKSPACE · MANAGEMENT</p>
      <h1>Workspace Management</h1>
      <p className={styles.intro}>
        Create workspace organizations, manage their projects and connect public GitHub
        repositories. These records belong to your local workspace; they do not create organizations
        or repositories on GitHub.
      </p>
      {error && (
        <p role="alert" className={styles.error}>
          {error}
        </p>
      )}
      {busy && <p role="status">Checking workspace…</p>}
      {!session ? (
        <p>
          <Link to="/login">Sign in with GitHub</Link>
        </p>
      ) : (
        <>
          <section className={styles.scope}>
            <div>
              <strong>{session.display_name}</strong>
              <p>One local installation owner. Existing projects are preserved.</p>
            </div>
            <div className={styles.actions}>
              <button disabled={busy || editing !== null} onClick={() => void action(refresh)}>
                Refresh workspace
              </button>
              <button
                disabled={busy || editing !== null}
                onClick={() =>
                  void action(async () => {
                    await workspaceRequest('auth/logout', mutation(session.csrf_token, {}))
                    setSession(null)
                    setWorkspace({ organizations: [], projects: [] })
                    navigate('/login')
                  })
                }
              >
                Sign out
              </button>
            </div>
          </section>
          <div className={styles.setup}>
            <section className={styles.card}>
              <h2>Choose your organization</h2>
              <label>
                Organization
                <select
                  className={formStyles.select}
                  value={org}
                  disabled={busy || editing !== null}
                  onChange={(event) => {
                    setOrg(event.target.value)
                    setProject('')
                  }}
                >
                  <option value="">Select an organization</option>
                  {workspace.organizations.map((row) => (
                    <option key={row.id} value={row.id}>
                      {row.name}
                    </option>
                  ))}
                </select>
              </label>
              {organization && (
                <EditName
                  key={organization.id}
                  kind="organization"
                  resource={organization}
                  csrf={session.csrf_token}
                  disabled={busy || (editing !== null && editing !== 'organization')}
                  onEditing={(active) => setEditing(active ? 'organization' : null)}
                  onRefresh={refresh}
                />
              )}
              {workspace.organizations.length === 0 && (
                <p>No organizations yet. Create your first workspace organization.</p>
              )}
            </section>
            <CreateResource
              disabled={busy || editing !== null}
              title="Create organization"
              path="onboarding/organizations"
              csrf={session.csrf_token}
              onCreated={async (id) => {
                await refresh()
                setOrg(id)
                setProject('')
              }}
            />
          </div>
          {org && (
            <div className={styles.setup}>
              <section className={styles.card}>
                <h2>Choose your project</h2>
                <label>
                  Project
                  <select
                    className={formStyles.select}
                    value={project}
                    disabled={busy || editing !== null}
                    onChange={(event) => setProject(event.target.value)}
                  >
                    <option value="">Select a project</option>
                    {workspace.projects
                      .filter((row) => row.org_id === org)
                      .map((row) => (
                        <option key={row.id} value={row.id}>
                          {row.name || row.repository || row.id}
                        </option>
                      ))}
                  </select>
                </label>
                {selected && (
                  <EditName
                    key={selected.id}
                    kind="project"
                    resource={selected}
                    csrf={session.csrf_token}
                    disabled={busy || (editing !== null && editing !== 'project')}
                    onEditing={(active) => setEditing(active ? 'project' : null)}
                    onRefresh={refresh}
                  />
                )}
                <p>
                  Unlinked projects stay disabled. New projects start with a zero dispatch budget
                  until configured by trusted local administration.
                </p>
              </section>
              <CreateResource
                key={org}
                disabled={busy || editing !== null}
                title="Create project"
                path="onboarding/projects"
                parent={{ org_id: org }}
                csrf={session.csrf_token}
                onCreated={async (id) => {
                  await refresh()
                  setProject(id)
                }}
              />
            </div>
          )}
          {selected && (
            <div className={styles.setup}>
              {selected.repository_id ? (
                <section className={styles.card}>
                  <h2>Repository connected</h2>
                  <p>{selected.repository}</p>
                  <p>
                    GitHub repository ID: {selected.repository_id}. Source registration and signed
                    forwarding are configured separately.
                  </p>
                  <button
                    className={styles.primary}
                    disabled={busy || editing !== null || !selected.enabled}
                    onClick={() =>
                      void action(async () => {
                        await workspaceRequest(
                          'onboarding/active-project',
                          mutation(session.csrf_token, { project_id: selected.id }),
                        )
                        navigate('/inbox')
                      })
                    }
                  >
                    Open project Inbox
                  </button>
                </section>
              ) : (
                <RepositoryLink
                  key={selected.id}
                  project={selected}
                  csrf={session.csrf_token}
                  onLinked={refresh}
                />
              )}
            </div>
          )}
          {session.active_project_id && (
            <p>
              <Link to="/inbox">Return to active project Inbox</Link>
            </p>
          )}
        </>
      )}
      <p>
        <Link to="/preview">Explore the synthetic workspace preview</Link>
      </p>
    </section>
  )
}
