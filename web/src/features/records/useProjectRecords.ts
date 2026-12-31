import { useInfiniteQuery, useQuery } from '@tanstack/react-query'
import { inboxRequest, type InboxItem, type LocalSession } from '../inbox/api'
import { workspaceRequest } from '../onboarding/api'
import type { TaskRecord } from './states'

type Page = { tasks: TaskRecord[]; next_cursor: string }

export function useProjectRecords(project: string | undefined) {
  const query = useInfiniteQuery({
    queryKey: ['project', project, 'history'],
    queryFn: ({ pageParam }) =>
      workspaceRequest<Page>(
        `workspace/projects/${project}/history${pageParam ? `?before=${encodeURIComponent(pageParam)}` : ''}`,
      ),
    initialPageParam: '',
    getNextPageParam: (page) => page.next_cursor || undefined,
    enabled: Boolean(project),
  })
  return { query, tasks: query.data?.pages.flatMap((page) => page.tasks) ?? [] }
}

// The Inbox API follows the active project of the server session, so check that both
// sides agree before the items are shown under a project.
export function useIntake(project: string | undefined) {
  return useQuery({
    queryKey: ['project', project, 'inbox'],
    queryFn: async () => {
      const session = await inboxRequest<LocalSession>('session')
      if (session.project_id !== project) throw new Error('The active project changed.')
      return inboxRequest<{ items: InboxItem[]; next_cursor: string }>('inbox')
    },
    enabled: Boolean(project),
  })
}

// History has no task title. The Inbox item that created the task does.
export function sourceIssue(items: InboxItem[] | undefined, task: string) {
  return items?.find((item) => item.task_id === task)
}

// History carries IDs only, so a task without a loaded Inbox item has no known title.
export function taskTitle(items: InboxItem[] | undefined, task: string) {
  return sourceIssue(items, task)?.snapshot.title ?? `Task ${task.slice(0, 8)}…${task.slice(-4)}`
}
