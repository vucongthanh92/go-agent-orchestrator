import { latestRun, runView } from '../features/records/states'
import { useIntake, useProjectRecords } from '../features/records/useProjectRecords'
import { useOwnerWorkspace } from '../features/session/useOwnerWorkspace'
import styles from './AppShell.module.css'

type Props = { to: string }

// Shows a number only when the API returned one. An unknown count has no badge.
export function NavBadge({ to }: Props) {
  if (to === '/inbox') return <InboxBadge />
  if (to === '/runs') return <RunsBadge />
  return null
}

function InboxBadge() {
  const { activeProject } = useOwnerWorkspace()
  const { data } = useIntake(activeProject?.archived_at ? undefined : activeProject?.id)
  const count = data?.items.filter((item) => !item.task_id).length
  return <Badge count={count} more={Boolean(data?.next_cursor)} label="tickets without a task" />
}

function RunsBadge() {
  const { activeProject } = useOwnerWorkspace()
  const { query, tasks } = useProjectRecords(activeProject?.id)
  const count = tasks.filter((task) => {
    const run = latestRun(task)
    return run && runView(run).group === 'attention'
  }).length
  return <Badge count={count} more={query.hasNextPage} label="runs need you" />
}

function Badge({ count, more, label }: { count?: number; more: boolean; label: string }) {
  if (!count) return null
  const text = more ? `${count}+` : String(count)
  return (
    <span className={styles.badge} title={`${text} ${label}`} aria-hidden="true">
      {text}
    </span>
  )
}
