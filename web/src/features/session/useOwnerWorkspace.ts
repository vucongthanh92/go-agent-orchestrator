import { useCallback } from 'react'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import {
  mutation,
  workspaceRequest,
  type LoginStatus,
  type OwnerSession,
  type Workspace,
} from '../onboarding/api'

export type OwnerWorkspace = { session: OwnerSession | null; workspace: Workspace }
const ownerKey = ['owner']
const signedOut: OwnerWorkspace = {
  session: null,
  workspace: { organizations: [], projects: [] },
}

async function loadOwner(): Promise<OwnerWorkspace> {
  const { session } = await workspaceRequest<LoginStatus>('auth/github')
  if (!session) return signedOut
  return { session, workspace: await workspaceRequest<Workspace>('onboarding') }
}

// The server session owns the active project. Every screen reads it from this one query.
export function useOwnerWorkspace() {
  const client = useQueryClient()
  const query = useQuery({ queryKey: ownerKey, queryFn: loadOwner })
  const { session, workspace } = query.data ?? signedOut
  const activeProject = workspace.projects.find((row) => row.id === session?.active_project_id)

  const refresh = useCallback(async () => {
    // Drop a read that started before the change we want to observe.
    await client.cancelQueries({ queryKey: ownerKey })
    await client.fetchQuery({ queryKey: ownerKey, queryFn: loadOwner, staleTime: 0 })
  }, [client])

  const activate = useCallback(
    async (csrf: string, project: string) => {
      await workspaceRequest('onboarding/active-project', mutation(csrf, { project_id: project }))
      await refresh()
    },
    [refresh],
  )

  const signOut = useCallback(
    async (csrf: string) => {
      await workspaceRequest('auth/logout', mutation(csrf, {}))
      // Project records must not outlive the session that was allowed to read them.
      client.removeQueries({ queryKey: ['project'] })
      client.setQueryData(ownerKey, signedOut)
    },
    [client],
  )

  return { query, session, workspace, activeProject, refresh, activate, signOut }
}
