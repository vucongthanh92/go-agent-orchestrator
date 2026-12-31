import { useState } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import { PageHeader } from '../components/PageHeader'
import type { OwnerSession, Project } from '../features/onboarding/api'
import { CreateManualTask } from '../features/onboarding/CreateManualTask'
import { RecordList } from '../features/records/RecordList'
import { TaskTable } from '../features/records/RecordTables'
import { latestRun, runView } from '../features/records/states'
import { taskTitle, useIntake, useProjectRecords } from '../features/records/useProjectRecords'
import { ProjectGate } from '../features/session/ProjectGate'
import { useExecutionProfile } from '../features/session/projectQueries'
import ui from '../components/ui.module.css'

export function TasksPage() {
  return (
    <section className={ui.page}>
      <PageHeader title="Tasks">
        A task is one accepted piece of work. Each attempt to finish it is a separate run.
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
  const { tasks } = useProjectRecords(project.id)
  const intake = useIntake(project.id)
  const canCreate = Boolean(project.enabled && project.repository_id && !project.archived_at)
  const profile = useExecutionProfile(canCreate ? project.id : undefined)
  const [creating, setCreating] = useState(false)
  const items = intake.data?.items
  const reload = () => void client.invalidateQueries({ queryKey: ['project', project.id] })
  return (
    <>
      <p className={ui.actions}>
        <button
          className={ui.primary}
          disabled={!canCreate}
          aria-expanded={creating}
          onClick={() => setCreating((open) => !open)}
        >
          {creating ? 'Hide task form' : 'New task'}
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
        group={(task) => {
          const run = latestRun(task)
          return run ? runView(run).group : 'unknown'
        }}
        text={(task) => `${taskTitle(items, task.id)} ${task.id}`}
      >
        {(rows) => <TaskTable tasks={rows} items={items} />}
      </RecordList>
      {intake.isError && (
        <p className={ui.small}>Issue titles are unavailable, so tasks show their ID.</p>
      )}
    </>
  )
}
