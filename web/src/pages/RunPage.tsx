import { Link, useParams } from 'react-router'
import type { Project } from '../features/onboarding/api'
import { RecordLookup } from '../features/records/RecordLookup'
import type { TaskRecord } from '../features/records/states'
import { sourceIssue, useIntake } from '../features/records/useProjectRecords'
import { toRunDetail } from '../features/runs/liveRun'
import { RunDetail } from '../features/runs/RunDetail'
import { ProjectGate } from '../features/session/ProjectGate'
import { useExecutionProfile } from '../features/session/projectQueries'
import ui from '../components/ui.module.css'

export function RunPage() {
  const { runId = '' } = useParams()
  return (
    <section className={ui.page}>
      <ProjectGate>
        {(project) => (
          <RecordLookup
            project={project.id}
            noun="run"
            find={(task) => task.runs.some((run) => run.run_id === runId)}
          >
            {(task) => <LiveRun key={runId} project={project} task={task} runId={runId} />}
          </RecordLookup>
        )}
      </ProjectGate>
    </section>
  )
}

type Props = { project: Project; task: TaskRecord; runId: string }

function LiveRun({ project, task, runId }: Props) {
  const intake = useIntake(project.id)
  const profile = useExecutionProfile(project.archived_at ? undefined : project.id)
  const record = task.runs.find((run) => run.run_id === runId)!
  const issue = sourceIssue(intake.data?.items, task.id)
  const run = toRunDetail(task, record, {
    title: issue?.snapshot.title,
    repository: project.repository.replace('https://github.com/', ''),
    branch: profile.data?.profile.target_branch,
  })
  return (
    <RunDetail
      run={run}
      needsHuman={record.state === 'NEEDS_HUMAN'}
      breadcrumb={
        <>
          <Link to="/runs">Runs</Link> / <Link to={`/tasks/${task.id}`}>Task</Link>
          {issue && (
            <>
              {' '}
              /{' '}
              <a href={issue.snapshot.url} target="_blank" rel="noreferrer">
                Ticket {issue.snapshot.key}
              </a>
            </>
          )}
        </>
      }
    />
  )
}
