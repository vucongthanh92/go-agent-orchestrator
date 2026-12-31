import { useQuery } from '@tanstack/react-query'
import { workspaceRequest } from '../onboarding/api'
import type { SourceStatus } from '../onboarding/TaskSources'
import type { SavedProfile } from '../onboarding/ExecutionProfile'

// Every key starts with ['project', id], so data from two projects never shares a cache entry.
export function useExecutionProfile(project: string | undefined) {
  return useQuery({
    queryKey: ['project', project, 'execution-profile'],
    queryFn: () =>
      workspaceRequest<SavedProfile>(`workspace/projects/${project}/execution-profile`),
    enabled: Boolean(project),
  })
}

export function useSourceStatus(project: string | undefined) {
  return useQuery({
    queryKey: ['project', project, 'task-sources'],
    queryFn: () => workspaceRequest<SourceStatus>(`workspace/projects/${project}/task-sources`),
    enabled: Boolean(project),
  })
}
