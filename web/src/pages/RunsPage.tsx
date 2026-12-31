import { useQueryClient } from '@tanstack/react-query'
import { Link } from 'react-router'
import { Metrics } from '../components/Metrics'
import { PageHeader } from '../components/PageHeader'
import { RecordList } from '../features/records/RecordList'
import { RunTable } from '../features/records/RecordTables'
import { runView, type Group } from '../features/records/states'
import { taskTitle, useIntake, useProjectRecords } from '../features/records/useProjectRecords'
import { ProjectGate } from '../features/session/ProjectGate'
import { countText } from '../lib/count'
import ui from '../components/ui.module.css'

export function RunsPage() {
  return (
    <section className={ui.page}>
      <PageHeader
        title="Runs"
        actions={
          <Link className={ui.button} to="/tasks">
            View tasks
          </Link>
        }
      >
        Every execution attempt in the active project.
      </PageHeader>
      <ProjectGate>{(project) => <ProjectRuns project={project.id} />}</ProjectGate>
    </section>
  )
}

function ProjectRuns({ project }: { project: string }) {
  const client = useQueryClient()
  const { query, tasks } = useProjectRecords(project)
  const items = useIntake(project).data?.items
  const rows = tasks.flatMap((task) =>
    task.runs.map((run, index) => ({ task, run, attempt: index + 1 })).reverse(),
  )
  const metric = (label: string, note: string, group: Group) => ({
    label,
    note,
    value: countText(
      query,
      rows.filter((row) => runView(row.run).group === group).length,
      query.hasNextPage,
    ),
  })
  return (
    <>
      <Metrics
        items={[
          metric('Running', 'Active attempts', 'running'),
          metric('Awaiting decision', 'Your input required', 'attention'),
          metric('Queued', 'Waiting for a worker', 'queued'),
          metric('Completed', 'Draft PR created', 'completed'),
        ]}
      />
      <p className={ui.actions}>
        <button onClick={() => void client.invalidateQueries({ queryKey: ['project', project] })}>
          Refresh
        </button>
      </p>
      <RecordList
        project={project}
        noun="runs"
        rows={rows}
        group={(row) => runView(row.run).group}
        text={(row) => `${taskTitle(items, row.task.id)} ${row.run.run_id}`}
      >
        {(visible) => <RunTable rows={visible} items={items} />}
      </RecordList>
      <p className={ui.notice}>
        Progress counts finished workflow steps, not a model estimate. Today the server queues a run
        when it creates a task. Choosing an approved task to run, update times and PR links need new
        browser APIs.
      </p>
    </>
  )
}
