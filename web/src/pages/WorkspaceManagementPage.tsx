import { useState } from 'react'
import { Link, useLocation, useNavigate, useSearchParams } from 'react-router'
import { useQueryClient } from '@tanstack/react-query'
import { PageHeader } from '../components/PageHeader'
import { EmptyState, Skeleton } from '../components/States'
import { Tabs } from '../components/Tabs'
import type { OwnerSession } from '../features/onboarding/api'
import { CreateResource } from '../features/onboarding/CreateResource'
import { ExecutionProfile } from '../features/onboarding/ExecutionProfile'
import { ProjectHistory } from '../features/onboarding/ProjectHistory'
import { PublishGrant } from '../features/onboarding/PublishGrant'
import { RepositoryLink } from '../features/onboarding/RepositoryLink'
import { ResourceSettings } from '../features/onboarding/ResourceSettings'
import { SetupChecklist } from '../features/onboarding/SetupChecklist'
import { TaskSources } from '../features/onboarding/TaskSources'
import { useOwnerWorkspace } from '../features/session/useOwnerWorkspace'
import styles from '../components/ui.module.css'

const intro =
  'Create workspace organizations, manage their projects and connect GitHub repositories. These records stay in your local workspace. They do not create organizations or repositories on GitHub.'

export function WorkspaceManagementPage() {
  const { query, session } = useOwnerWorkspace()
  const { state } = useLocation() as { state: { project?: string } | null }
  if (session) return <WorkspaceSettings key={state?.project ?? ''} session={session} />
  return (
    <section className={styles.page}>
      <PageHeader title="Workspace Management">{intro}</PageHeader>
      {query.isPending ? (
        <Skeleton label="Checking workspace…" />
      ) : (
        <>
          {query.isError && (
            <p role="alert" className={styles.error}>
              Local workspace unavailable. Check the API and GitHub configuration.
            </p>
          )}
          <EmptyState title="Sign in to manage your workspace">
            <p>
              <Link to="/login">Sign in with GitHub</Link>
            </p>
          </EmptyState>
        </>
      )}
      <p>
        <Link to="/preview">Explore the synthetic workspace preview</Link>
      </p>
    </section>
  )
}

function WorkspaceSettings({ session }: { session: OwnerSession }) {
  // Kept on tab changes, because a new state would remount this page.
  const { state } = useLocation()
  const navigate = useNavigate()
  const client = useQueryClient()
  const { workspace, activeProject, refresh, activate, signOut } = useOwnerWorkspace()
  const [params, setParams] = useSearchParams()
  const [org, setOrg] = useState(activeProject?.org_id ?? '')
  const [project, setProject] = useState(activeProject?.id ?? '')
  const [busy, setBusy] = useState(false)
  // Names the one form that is open. Everything else waits until it closes.
  const [editing, setEditing] = useState<string | null>(null)
  const [showArchived, setShowArchived] = useState(false)
  const [error, setError] = useState('')
  const organizations = workspace.organizations.filter((row) => showArchived || !row.archived_at)
  const projects = workspace.projects.filter(
    (row) => row.org_id === org && (showArchived || !row.archived_at),
  )
  const organization = organizations.find((row) => row.id === org)
  const selected = organization && projects.find((row) => row.id === project)
  const ready = Boolean(selected?.enabled && selected.repository_id && !selected.archived_at)
  const locked = busy || editing !== null
  const csrf = session.csrf_token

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
  function open(section: string) {
    setParams({ section }, { replace: true, state })
  }
  function reload(name: string) {
    void client.invalidateQueries({ queryKey: ['project', project, name] })
  }

  const chooseProject = (
    <EmptyState title="Choose a project">
      <p>Select an organization and a project above to see these settings.</p>
    </EmptyState>
  )
  const needsRepository = (
    <EmptyState title="Not available for this project yet">
      <p>Use an active project with a linked repository.</p>
    </EmptyState>
  )

  const tabs = [
    {
      id: 'general',
      label: 'General',
      content: (
        <>
          <div className={styles.grid}>
            {organization ? (
              <ResourceSettings
                key={organization.id}
                kind="organization"
                resource={organization}
                csrf={csrf}
                busy={busy}
                editing={editing}
                onEditing={setEditing}
                onRefresh={refresh}
              />
            ) : (
              <EmptyState title="No organization selected">
                <p>
                  {workspace.organizations.length === 0
                    ? 'No organizations yet. Create your first workspace organization.'
                    : 'Select an organization above, or create one.'}
                </p>
              </EmptyState>
            )}
            <CreateResource
              disabled={locked}
              title="Create organization"
              path="onboarding/organizations"
              csrf={csrf}
              onCreated={async (id) => {
                await refresh()
                setOrg(id)
                setProject('')
              }}
            />
          </div>
          {organization && (
            <div className={styles.grid}>
              {selected ? (
                <ResourceSettings
                  key={selected.id}
                  kind="project"
                  resource={selected}
                  csrf={csrf}
                  busy={busy}
                  editing={editing}
                  onEditing={setEditing}
                  onRefresh={refresh}
                />
              ) : (
                <EmptyState title="No project selected">
                  <p>Select a project above, or create one.</p>
                </EmptyState>
              )}
              <CreateResource
                key={org}
                disabled={locked || !!organization.archived_at}
                title="Create project"
                path="onboarding/projects"
                parent={{ org_id: org }}
                csrf={csrf}
                onCreated={async (id) => {
                  await refresh()
                  setProject(id)
                }}
              />
            </div>
          )}
          <p className={styles.small}>
            Unlinked projects stay disabled. New projects start with a zero dispatch budget until
            configured by trusted local administration.
          </p>
        </>
      ),
    },
    {
      id: 'repository',
      label: 'Repository',
      content: !selected ? (
        chooseProject
      ) : (
        <div className={styles.grid} key={selected.id}>
          {selected.archived_at ? (
            <section className={styles.card}>
              <h2>Archived project</h2>
              <p>{selected.repository || selected.name}</p>
              <p>Restore this project before selecting its Inbox or accepting new work.</p>
            </section>
          ) : selected.repository_id ? (
            <section className={styles.card}>
              <h2>Repository connected</h2>
              <p>{selected.repository}</p>
              <p>
                GitHub repository ID: {selected.repository_id}. Source registration and signed
                forwarding are configured separately.
              </p>
              <button
                className={styles.primary}
                disabled={locked || !selected.enabled}
                onClick={() =>
                  void action(async () => {
                    await activate(csrf, selected.id)
                    navigate('/inbox')
                  })
                }
              >
                Open project Inbox
              </button>
            </section>
          ) : (
            <RepositoryLink project={selected} csrf={csrf} onLinked={refresh} />
          )}
          {ready && workspace.publish_app_configured && (
            <PublishGrant
              project={selected.id}
              csrf={csrf}
              configured={selected.publish_grant_configured ?? false}
              disabled={locked}
              onChanged={refresh}
            />
          )}
          {ready && !workspace.publish_app_configured && (
            <section className={styles.card}>
              <h2>GitHub publish grant</h2>
              <p>
                Publishing is a separate permission from repository read access. No publish app is
                configured on this appliance.
              </p>
            </section>
          )}
        </div>
      ),
    },
    {
      id: 'integrations',
      label: 'Integrations',
      content: !selected ? (
        chooseProject
      ) : !ready ? (
        needsRepository
      ) : (
        <TaskSources
          key={selected.id}
          project={selected.id}
          csrf={csrf}
          disabled={locked}
          onChanged={() => reload('task-sources')}
        />
      ),
    },
    {
      id: 'execution',
      label: 'Execution profile',
      content: !selected ? (
        chooseProject
      ) : !ready ? (
        needsRepository
      ) : (
        <ExecutionProfile
          key={selected.id}
          project={selected.id}
          csrf={csrf}
          disabled={locked}
          onSaved={() => reload('execution-profile')}
        />
      ),
    },
    {
      id: 'history',
      label: 'History',
      content: selected ? (
        <ProjectHistory key={selected.id} project={selected.id} />
      ) : (
        chooseProject
      ),
    },
  ]
  const section = params.get('section')
  const active = tabs.some((tab) => tab.id === section) ? section! : 'general'

  return (
    <section className={styles.page}>
      <PageHeader
        title="Workspace Management"
        actions={
          <>
            <button disabled={locked} onClick={() => void action(refresh)}>
              Refresh workspace
            </button>
            <button
              disabled={locked}
              onClick={() =>
                void action(async () => {
                  await signOut(csrf)
                  navigate('/login')
                })
              }
            >
              Sign out
            </button>
          </>
        }
      >
        {intro}
      </PageHeader>
      {error && (
        <p role="alert" className={styles.error}>
          {error}
        </p>
      )}
      <div className={styles.filters}>
        <label>
          Organization
          <select
            value={organization?.id ?? ''}
            disabled={locked}
            onChange={(event) => {
              setOrg(event.target.value)
              setProject('')
            }}
          >
            <option value="">Select an organization</option>
            {organizations.map((row) => (
              <option key={row.id} value={row.id}>
                {row.name}
              </option>
            ))}
          </select>
        </label>
        {organization && (
          <label>
            Project
            <select
              value={selected?.id ?? ''}
              disabled={locked}
              onChange={(event) => setProject(event.target.value)}
            >
              <option value="">Select a project</option>
              {projects.map((row) => (
                <option key={row.id} value={row.id}>
                  {row.name || row.repository || row.id}
                </option>
              ))}
            </select>
          </label>
        )}
        <label className={styles.confirm}>
          <input
            type="checkbox"
            checked={showArchived}
            disabled={editing !== null}
            onChange={(event) => {
              setShowArchived(event.target.checked)
              setOrg('')
              setProject('')
            }}
          />
          Show archived workspaces
        </label>
      </div>
      {selected && !selected.archived_at && (
        <SetupChecklist
          project={selected}
          publishApp={workspace.publish_app_configured ?? false}
          onOpen={open}
        />
      )}
      <Tabs label="Workspace settings" tabs={tabs} active={active} onChange={open} />
    </section>
  )
}
