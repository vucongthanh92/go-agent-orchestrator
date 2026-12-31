import { Link } from 'react-router'
import { useQueryClient } from '@tanstack/react-query'
import { PageHeader } from '../components/PageHeader'
import { EmptyState, ErrorState, Skeleton } from '../components/States'
import { StatusBadge } from '../components/StatusBadge'
import type { Project } from '../features/onboarding/api'
import { TaskTable } from '../features/records/RecordTables'
import { latestRun, runView, type Group } from '../features/records/states'
import { useIntake, useProjectRecords } from '../features/records/useProjectRecords'
import { ProjectGate } from '../features/session/ProjectGate'
import { useSourceStatus } from '../features/session/projectQueries'
import styles from './OverviewPage.module.css'
import ui from '../components/ui.module.css'

export function OverviewPage() {
  return (
    <section className={ui.page}>
      <PageHeader title="Overview">
        What needs you first, then what is running and whether the local setup is healthy.
      </PageHeader>
      <ProjectGate>
        {(project) => <ProjectOverview key={project.id} project={project} />}
      </ProjectGate>
    </section>
  )
}

const cards: { group: Group; label: string }[] = [
  { group: 'attention', label: 'Needs attention' },
  { group: 'running', label: 'Running' },
  { group: 'queued', label: 'Queued' },
]

function ProjectOverview({ project }: { project: Project }) {
  const client = useQueryClient()
  const { query, tasks } = useProjectRecords(project.id)
  const intake = useIntake(project.archived_at ? undefined : project.id)
  const inGroup = (group: Group) =>
    tasks.filter((task) => {
      const run = latestRun(task)
      return run && runView(run).group === group
    })
  const waiting = intake.data?.items.filter((item) => !item.task_id)
  // "+" marks a count that covers only the first page of records.
  const count = (value: number, more: boolean) => (more ? `${value}+` : String(value))
  const attention = inGroup('attention')
  return (
    <>
      <div className={styles.metrics}>
        {cards.map(({ group, label }) => (
          <Link key={group} to={`/tasks?status=${group}`}>
            <span>{label}</span>{' '}
            <strong>
              {query.data ? (
                count(inGroup(group).length, query.hasNextPage)
              ) : (
                <Missing {...query} />
              )}
            </strong>
          </Link>
        ))}
        <Link to="/inbox">
          <span>Inbox requests to review</span>{' '}
          <strong>
            {waiting ? (
              count(waiting.length, Boolean(intake.data?.next_cursor))
            ) : (
              <Missing {...intake} />
            )}
          </strong>
        </Link>
      </div>
      <div className={ui.sectionHeading}>
        <h2>Needs your attention</h2>
        <button
          onClick={() => void client.invalidateQueries({ queryKey: ['project', project.id] })}
        >
          Refresh
        </button>
      </div>
      {query.isPending ? (
        <Skeleton label="Loading tasks…" />
      ) : query.isError ? (
        <ErrorState
          message={`Tasks unavailable. ${query.error.message}`}
          onRetry={() => void query.refetch()}
        />
      ) : attention.length ? (
        <TaskTable tasks={attention} items={intake.data?.items} />
      ) : (
        <EmptyState title="Nothing needs you right now">
          <p>
            {tasks.length
              ? 'No loaded task waits for a decision.'
              : 'No tasks yet. Accept an Inbox request to create the first one.'}
          </p>
        </EmptyState>
      )}
      <Health project={project} />
    </>
  )
}

function Missing({ isError }: { isError: boolean }) {
  return <span className={styles.missing}>{isError ? 'Unavailable' : 'Loading'}</span>
}

function Health({ project }: { project: Project }) {
  const linked = Boolean(project.enabled && project.repository_id && !project.archived_at)
  const sources = useSourceStatus(linked ? project.id : undefined)
  const connections = sources.data?.connections ?? []
  return (
    <section className={`${ui.card} ${styles.health}`}>
      <h2>Local health</h2>
      <dl className={ui.facts}>
        <dt>Workspace API</dt>
        <dd>
          <StatusBadge tone="success" label="Connected" />
        </dd>
        <dt>Task sources</dt>
        <dd>
          {!linked ? (
            <StatusBadge tone="neutral" label="Needs an active project with a repository" />
          ) : sources.isError ? (
            <StatusBadge tone="danger" label="Unavailable" />
          ) : sources.isPending ? (
            <StatusBadge tone="neutral" label="Checking" />
          ) : connections.length === 0 ? (
            <StatusBadge tone="attention" label="None connected" />
          ) : connections.every((row) => row.available) ? (
            <StatusBadge tone="success" label={`${connections.length} verified`} />
          ) : (
            <StatusBadge tone="danger" label="A source is unavailable" />
          )}{' '}
          <Link to="/settings?section=integrations">Manage</Link>
        </dd>
        <dt>Agent runtime</dt>
        <dd>
          <StatusBadge tone="neutral" label="Unavailable" /> No runtime status in the browser API
          yet.
        </dd>
      </dl>
    </section>
  )
}
