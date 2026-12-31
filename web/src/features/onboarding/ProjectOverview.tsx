import { Metrics } from '../../components/Metrics'
import { countText } from '../../lib/count'
import { latestRun, runView, type Group } from '../records/states'
import { useProjectRecords } from '../records/useProjectRecords'
import { useExecutionProfile } from '../session/projectQueries'
import type { Organization, Project } from './api'
import { ProjectHistory } from './ProjectHistory'
import { ResourceSettings, type EditProps } from './ResourceSettings'
import { SetupChecklist } from './SetupChecklist'
import ui from '../../components/ui.module.css'

type Props = EditProps & {
  project: Project
  organization: Organization
  publishApp: boolean
  onTab: (tab: string) => void
}

const cards: { group: Group; label: string }[] = [
  { group: 'attention', label: 'Needs attention' },
  { group: 'running', label: 'Running' },
  { group: 'queued', label: 'Queued' },
  { group: 'completed', label: 'Completed' },
]

export function ProjectOverview({ project, organization, publishApp, onTab, ...edit }: Props) {
  const ready = Boolean(project.enabled && project.repository_id && !project.archived_at)
  const { query, tasks } = useProjectRecords(project.id)
  const profile = useExecutionProfile(ready ? project.id : undefined)
  const inGroup = (group: Group) =>
    tasks.filter((task) => {
      const run = latestRun(task)
      return run && runView(run).group === group
    }).length
  return (
    <>
      <Metrics
        items={cards.map(({ group, label }) => ({
          label,
          value: countText(query, inGroup(group), query.hasNextPage),
          note: 'Tasks by latest run',
        }))}
      />
      <section className={ui.card}>
        <h2>Project details</h2>
        <dl className={ui.facts}>
          <dt>Project name</dt>
          <dd>{project.name || 'Not set'}</dd>
          <dt>Organization</dt>
          <dd>{organization.name}</dd>
          <dt>Repository</dt>
          <dd>{project.repository.replace('https://github.com/', '') || 'Not linked'}</dd>
          <dt>Target branch</dt>
          <dd>{profile.data?.profile.target_branch ?? 'Unavailable'}</dd>
        </dl>
        <ResourceSettings kind="project" resource={project} {...edit} />
      </section>
      {!project.archived_at && (
        <SetupChecklist project={project} publishApp={publishApp} onOpen={onTab} />
      )}
      <ProjectHistory project={project.id} />
    </>
  )
}
