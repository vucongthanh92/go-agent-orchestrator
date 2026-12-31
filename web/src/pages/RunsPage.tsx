import { useQueryClient } from '@tanstack/react-query'
import { PageHeader } from '../components/PageHeader'
import { RecordList } from '../features/records/RecordList'
import { RunTable } from '../features/records/RecordTables'
import { runView } from '../features/records/states'
import { taskTitle, useIntake, useProjectRecords } from '../features/records/useProjectRecords'
import { ProjectGate } from '../features/session/ProjectGate'
import ui from '../components/ui.module.css'

export function RunsPage() {
  return (
    <section className={ui.page}>
      <PageHeader title="Runs">
        Every execution attempt in the active project. Start time, duration, provider and PR link
        are not in the browser API yet.
      </PageHeader>
      <ProjectGate>{(project) => <ProjectRuns project={project.id} />}</ProjectGate>
    </section>
  )
}

function ProjectRuns({ project }: { project: string }) {
  const client = useQueryClient()
  const { tasks } = useProjectRecords(project)
  const items = useIntake(project).data?.items
  const rows = tasks.flatMap((task) =>
    task.runs.map((run, index) => ({ task, run, attempt: index + 1 })).reverse(),
  )
  return (
    <>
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
    </>
  )
}
