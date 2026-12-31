import { useState } from 'react'
import { Link, useLocation, useNavigate, useSearchParams } from 'react-router'
import { PageHeader } from '../components/PageHeader'
import { EmptyState, ErrorState, Skeleton } from '../components/States'
import type { OwnerSession } from '../features/onboarding/api'
import { CreateResource } from '../features/onboarding/CreateResource'
import { OrganizationPanel } from '../features/onboarding/OrganizationPanel'
import { OrganizationTree } from '../features/onboarding/OrganizationTree'
import { ProjectPanel } from '../features/onboarding/ProjectPanel'
import { WorkspaceSummary } from '../features/onboarding/WorkspaceSummary'
import { useOwnerWorkspace } from '../features/session/useOwnerWorkspace'
import styles from './WorkspacePage.module.css'
import ui from '../components/ui.module.css'

const intro =
  'Manage organizations, projects and their connections. These records stay on this machine and create nothing on GitHub.'

export function WorkspacePage() {
  const { query, session, refresh } = useOwnerWorkspace()
  const { state } = useLocation() as { state: { project?: string } | null }
  // A project switch in the top bar starts the page again, so no form keeps old input.
  if (session) return <Workspace key={state?.project ?? ''} session={session} />
  return (
    <section className={ui.page}>
      <PageHeader title="Workspace">{intro}</PageHeader>
      {query.isPending ? (
        <Skeleton label="Checking workspace…" />
      ) : (
        <>
          {query.isError && (
            <ErrorState
              message="Local workspace unavailable. Check the API and GitHub configuration."
              onRetry={() => void refresh().catch(() => undefined)}
            />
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

type Form = 'organization' | 'project' | null

function Workspace({ session }: { session: OwnerSession }) {
  // Kept on selection changes, because a new state would remount this page.
  const { state } = useLocation()
  const navigate = useNavigate()
  const { workspace, activeProject, refresh, activate } = useOwnerWorkspace()
  const [params, setParams] = useSearchParams()
  const [busy, setBusy] = useState(false)
  // Names the one edit form that is open. Everything else waits until it closes.
  const [editing, setEditing] = useState<string | null>(null)
  const [creating, setCreating] = useState<Form>(null)
  const [error, setError] = useState('')
  const locked = busy || editing !== null
  const csrf = session.csrf_token

  // The URL holds the selection, so refresh and the back button keep it.
  const orgParam = params.get('org')
  const project = orgParam
    ? undefined
    : (workspace.projects.find((row) => row.id === params.get('manage')) ?? activeProject)
  const organization = workspace.organizations.find(
    (row) => row.id === (orgParam ?? project?.org_id),
  )

  function select(kind: 'org' | 'manage', id: string) {
    const tab = params.get('tab')
    setParams({ [kind]: id, ...(kind === 'manage' && tab ? { tab } : {}) }, { state })
  }
  function openTab(tab: string) {
    const next = new URLSearchParams(params)
    next.set('tab', tab)
    setParams(next, { replace: true, state })
  }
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
  // Tasks, Inbox and Runs follow the active project, so the server must confirm it first.
  const openProject = (id: string, path: string) =>
    void action(async () => {
      await activate(csrf, id)
      navigate(path)
    })
  const toggle = (form: Form) => setCreating((open) => (open === form ? null : form))
  const shared = { csrf, busy, editing, onEditing: setEditing, onRefresh: refresh }

  return (
    <section className={ui.page}>
      <PageHeader
        title="Workspace"
        actions={
          <button disabled={locked} onClick={() => void action(refresh)}>
            Refresh workspace
          </button>
        }
      >
        {intro}
      </PageHeader>
      {error && <ErrorState message={error} />}
      <div className={styles.layout}>
        <div>
          <OrganizationTree
            workspace={workspace}
            selected={project?.id ?? organization?.id}
            locked={locked}
            onManageOrganization={(id) => select('org', id)}
            onManageProject={(id) => select('manage', id)}
            onOpenTasks={(id) => openProject(id, '/tasks')}
          >
            <button
              disabled={locked}
              aria-expanded={creating === 'organization'}
              onClick={() => toggle('organization')}
            >
              + Organization
            </button>
            <button
              disabled={locked || !organization || !!organization.archived_at}
              aria-expanded={creating === 'project'}
              onClick={() => toggle('project')}
            >
              + Project
            </button>
          </OrganizationTree>
          {/* Hidden, not removed: an unconfirmed request must keep its input and key. */}
          <div hidden={creating !== 'organization'}>
            <CreateResource
              disabled={locked}
              title="Create organization"
              path="onboarding/organizations"
              csrf={csrf}
              onCreated={async (id) => {
                await refresh()
                setCreating(null)
                select('org', id)
              }}
            />
          </div>
          {organization && (
            <div hidden={creating !== 'project'}>
              <CreateResource
                key={organization.id}
                disabled={locked || !!organization.archived_at}
                title="Create project"
                note={`In ${organization.name}. A new project stays disabled until a repository is linked, and starts with a zero dispatch budget.`}
                path="onboarding/projects"
                parent={{ org_id: organization.id }}
                csrf={csrf}
                onCreated={async (id) => {
                  await refresh()
                  setCreating(null)
                  select('manage', id)
                }}
              />
            </div>
          )}
          <WorkspaceSummary workspace={workspace} />
        </div>
        {project && organization ? (
          <ProjectPanel
            key={project.id}
            project={project}
            organization={organization}
            owner={session.display_name}
            publishApp={workspace.publish_app_configured ?? false}
            tab={params.get('tab')}
            onTab={openTab}
            onOpen={(path) => openProject(project.id, path)}
            {...shared}
          />
        ) : organization ? (
          <OrganizationPanel key={organization.id} organization={organization} {...shared} />
        ) : (
          <EmptyState title="Nothing selected">
            <p>
              {workspace.organizations.length === 0
                ? 'No organizations yet. Create your first workspace organization.'
                : 'Choose Manage next to an organization or a project.'}
            </p>
          </EmptyState>
        )}
      </div>
    </section>
  )
}
