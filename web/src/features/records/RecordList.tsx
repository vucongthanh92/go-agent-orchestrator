import type { ReactNode } from 'react'
import { useSearchParams } from 'react-router'
import { EmptyState, ErrorState, Skeleton } from '../../components/States'
import { groups, type Group } from './states'
import { useProjectRecords } from './useProjectRecords'
import ui from '../../components/ui.module.css'

type Props<Row> = {
  project: string
  noun: string
  rows: Row[]
  group: (row: Row) => Group
  text: (row: Row) => string
  children: (rows: Row[]) => ReactNode
}

// Filters, counts and paging are the same for tasks and runs. Only the rows differ.
export function RecordList<Row>({ project, noun, rows, group, text, children }: Props<Row>) {
  const { query } = useProjectRecords(project)
  const [params, setParams] = useSearchParams()
  const status = params.get('status') ?? 'all'
  const search = params.get('search') ?? ''
  function filter(key: string, value: string) {
    const next = new URLSearchParams(params)
    if (value && value !== 'all') next.set(key, value)
    else next.delete(key)
    setParams(next, { replace: true })
  }

  if (query.isPending) return <Skeleton label={`Loading ${noun}…`} />
  if (query.isError && !query.data)
    return (
      <ErrorState
        message={`${noun[0].toUpperCase()}${noun.slice(1)} unavailable. ${query.error.message}`}
        onRetry={() => void query.refetch()}
      />
    )
  const visible = rows.filter(
    (row) =>
      (status === 'all' || group(row) === status) &&
      text(row).toLowerCase().includes(search.toLowerCase()),
  )
  return (
    <>
      <div className={ui.filters}>
        <div className={ui.segments} role="group" aria-label={`Filter ${noun} by status`}>
          {groups.map((item) => (
            <button
              key={item.id}
              aria-pressed={status === item.id}
              onClick={() => filter('status', item.id)}
            >
              {item.label}{' '}
              {item.id === 'all'
                ? rows.length
                : rows.filter((row) => group(row) === item.id).length}
            </button>
          ))}
        </div>
        <label>
          Search {noun}
          <input
            type="search"
            placeholder="Title or ID"
            value={search}
            onChange={(event) => filter('search', event.target.value)}
          />
        </label>
      </div>
      {query.isError && (
        <ErrorState
          message={`Could not load more. Showing the ${noun} loaded earlier.`}
          onRetry={() => void query.refetch()}
        />
      )}
      {visible.length > 0 ? (
        children(visible)
      ) : (
        <EmptyState title={rows.length ? `No matching ${noun}` : `No ${noun} yet`}>
          <p>
            {rows.length
              ? 'Try another filter, or load older records.'
              : 'Accept an Inbox request or create a manual task to start.'}
          </p>
        </EmptyState>
      )}
      <p className={ui.small}>
        Counts cover loaded records only.{' '}
        {query.hasNextPage && (
          <button disabled={query.isFetchingNextPage} onClick={() => void query.fetchNextPage()}>
            {query.isFetchingNextPage ? 'Loading…' : 'Load older records'}
          </button>
        )}
      </p>
    </>
  )
}
