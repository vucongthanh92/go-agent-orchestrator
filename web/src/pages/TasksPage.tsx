import { useState } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import { Link } from 'react-router'
import { Metrics } from '../components/Metrics'
import { PageHeader } from '../components/PageHeader'
import type { OwnerSession, Project } from '../features/onboarding/api'
import { CreateManualTask } from '../features/onboarding/CreateManualTask'
import { RecordList } from '../features/records/RecordList'
import { TaskTable } from '../features/records/RecordTables'
import { latestRun, runView, type Group, type TaskRecord } from '../features/records/states'
import { taskTitle, useIntake, useProjectRecords } from '../features/records/useProjectRecords'
import { ProjectGate } from '../features/session/ProjectGate'
import { useExecutionProfile } from '../features/session/projectQueries'
import { countText } from '../lib/count'
import ui from '../components/ui.module.css'

export function TasksPage() {
  return (
    <section className={ui.page}>
      <PageHeader
        title="Tasks"
        actions={
          <Link className={ui.button} to="/inbox">
            View Inbox
          </Link>
        }
      >
        A task is one internal piece of work. Each attempt to finish it is a separate run.
      </PageHeader>
      <ProjectGate>
        {(project, session) => (
          <ProjectTasks key={project.id} project={project} session={session} />
        )}
      </ProjectGate>
    </section>
  )
}

function ProjectTasks({ project, session }: { project: Project; session: OwnerSession }) {
  const client = useQueryClient()
  const { query, tasks } = useProjectRecords(project.id)
  const intake = useIntake(project.id)
  const canCreate = Boolean(project.enabled && project.repository_id && !project.archived_at)
  const profile = useExecutionProfile(canCreate ? project.id : undefined)
  const [creating, setCreating] = useState(false)
  const items = intake.data?.items
  const group = (task: TaskRecord): Group => {
    const run = latestRun(task)
    return run ? runView(run).group : 'unknown'
  }
  const metric = (label: string, note: string, id?: Group) => ({
    label,
    note,
    value: countText(
      query,
      id ? tasks.filter((task) => group(task) === id).length : tasks.length,
      query.hasNextPage,
    ),
  })
  const reload = () => void client.invalidateQueries({ queryKey: ['project', project.id] })
  return (
    <>
      <Metrics
        items={[
          metric('All tasks', 'In this project'),
          metric('Needs attention', 'Waiting for your decision', 'attention'),
          metric('Running', 'Latest run is active', 'running'),
          metric('Completed', 'Draft PR created', 'completed'),
        ]}
      />
      <p className={ui.notice}>
        Planner proposals, priority, story points and task approval have no server API yet. Tasks
        below were created directly. <Link to="/preview/review">See the planned review screen</Link>{' '}
        with sample data.
      </p>
      <p className={ui.actions}>
        <button
          className={ui.primary}
          disabled={!canCreate}
          aria-expanded={creating}
          onClick={() => setCreating((open) => !open)}
        >
          {creating ? 'Hide task form' : '+ Manual task'}
        </button>
        <button onClick={reload}>Refresh</button>
      </p>
      {/* Hidden, not removed: an unconfirmed request must keep its idempotency key. */}
      <div hidden={!creating}>
        {canCreate && (
          <CreateManualTask
            project={project.id}
            csrf={session.csrf_token}
            disabled={false}
            repository={project.repository}
            branch={profile.data?.profile.target_branch}
            onCreated={reload}
          />
        )}
      </div>
      <RecordList
        project={project.id}
        noun="tasks"
        rows={tasks}
        group={group}
        text={(task) => `${taskTitle(items, task.id)} ${task.id}`}
      >
        {(rows) => <TaskTable tasks={rows} items={items} />}
      </RecordList>
      {intake.isError && (
        <p className={ui.small}>Ticket titles are unavailable, so tasks show their ID.</p>
      )}
    </>
  )
}
