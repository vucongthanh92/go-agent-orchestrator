import type { ReactNode } from 'react'
import { EmptyState, ErrorState, Skeleton } from '../../components/States'
import type { TaskRecord } from './states'
import { useProjectRecords } from './useProjectRecords'

type Props = {
  project: string
  noun: string
  find: (task: TaskRecord) => boolean
  children: (task: TaskRecord) => ReactNode
}

// There is no "get one task or run" browser API, so details come from the history pages.
export function RecordLookup({ project, noun, find, children }: Props) {
  const { query, tasks } = useProjectRecords(project)
  const task = tasks.find(find)
  if (task) return children(task)
  if (query.isPending) return <Skeleton label={`Loading ${noun}…`} />
  if (query.isError)
    return (
      <ErrorState
        message={`This ${noun} is unavailable. ${query.error.message}`}
        onRetry={() => void query.refetch()}
      />
    )
  return (
    <EmptyState title={`This ${noun} is not in the loaded records`}>
      <p>It may belong to another project or be older than the records loaded so far.</p>
      {query.hasNextPage && (
        <button disabled={query.isFetchingNextPage} onClick={() => void query.fetchNextPage()}>
          {query.isFetchingNextPage ? 'Loading…' : 'Load older records'}
        </button>
      )}
    </EmptyState>
  )
}
