import type { ReactNode } from 'react'
import { Link } from 'react-router'
import { EmptyState, ErrorState, Skeleton } from '../../components/States'
import type { OwnerSession, Project } from '../onboarding/api'
import { useOwnerWorkspace } from './useOwnerWorkspace'
import ui from '../../components/ui.module.css'

type Props = { children: (project: Project, session: OwnerSession) => ReactNode }

// Live project screens render only for a signed-in owner with an active project.
export function ProjectGate({ children }: Props) {
  const { query, session, activeProject, refresh } = useOwnerWorkspace()
  if (query.isPending) return <Skeleton label="Checking workspace…" />
  if (!session)
    return (
      <>
        {query.isError && (
          <ErrorState
            message="Workspace API unavailable. No sample data is shown in its place."
            onRetry={() => void refresh().catch(() => undefined)}
          />
        )}
        <EmptyState title="Sign in to see your projects">
          <p>
            <Link to="/login">Sign in with GitHub</Link>
          </p>
          <p>
            <Link to="/preview">Explore the synthetic workspace preview</Link>
          </p>
        </EmptyState>
      </>
    )
  if (!activeProject)
    return (
      <EmptyState title="No project selected">
        <p>Choose a project in the top bar, or set one up.</p>
        <p>
          <Link to="/workspace">Open Workspace</Link>
        </p>
      </EmptyState>
    )
  return (
    <>
      {activeProject.archived_at && (
        <p className={ui.warning}>
          This project is archived. Its records are read only until you restore it in{' '}
          <Link to="/workspace">Workspace</Link>.
        </p>
      )}
      {children(activeProject, session)}
    </>
  )
}
