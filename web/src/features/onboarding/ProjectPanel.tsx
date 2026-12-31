import { useQueryClient } from '@tanstack/react-query'
import { EmptyState } from '../../components/States'
import { Tabs } from '../../components/Tabs'
import type { Organization, Project } from './api'
import { AIContextPanel } from './AIContextPanel'
import { ExecutionProfile } from './ExecutionProfile'
import { MembersPanel } from './MembersPanel'
import { PanelHeading } from './PanelHeading'
import { ProjectOverview } from './ProjectOverview'
import { RepositoryConnection } from './RepositoryConnection'
import type { EditProps } from './ResourceSettings'
import { TaskSources } from './TaskSources'
import ui from '../../components/ui.module.css'

type Props = EditProps & {
  project: Project
  organization: Organization
  owner: string
  publishApp: boolean
  tab: string | null
  onTab: (tab: string) => void
  onOpen: (path: string) => void
}

export function ProjectPanel(props: Props) {
  const { project, organization, owner, publishApp, tab, onTab, onOpen, ...edit } = props
  const client = useQueryClient()
  const ready = Boolean(project.enabled && project.repository_id && !project.archived_at)
  const locked = edit.busy || edit.editing !== null
  const reload = (name: string) =>
    void client.invalidateQueries({ queryKey: ['project', project.id, name] })
  const needsRepository = (
    <EmptyState title="Not available for this project yet">
      <p>Use an active project with a linked repository.</p>
    </EmptyState>
  )
  const tabs = [
    {
      id: 'overview',
      label: 'Overview',
      content: (
        <ProjectOverview
          project={project}
          organization={organization}
          publishApp={publishApp}
          onTab={onTab}
          {...edit}
        />
      ),
    },
    { id: 'members', label: 'Members', content: <MembersPanel owner={owner} /> },
    { id: 'context', label: 'AI context', content: <AIContextPanel /> },
    {
      id: 'policies',
      label: 'Policies',
      content: ready ? (
        <>
          <ExecutionProfile
            project={project.id}
            csrf={edit.csrf}
            disabled={locked}
            onSaved={() => reload('execution-profile')}
          />
          <p className={ui.small}>
            Each save creates a new policy revision on the server, and existing runs keep theirs.
            Earlier revisions cannot be listed here yet.
          </p>
        </>
      ) : (
        needsRepository
      ),
    },
    {
      id: 'connections',
      label: 'Connections',
      content: (
        <>
          <RepositoryConnection
            project={project}
            csrf={edit.csrf}
            locked={locked}
            publishApp={publishApp}
            onRefresh={edit.onRefresh}
            onOpenInbox={() => onOpen('/inbox')}
          />
          {ready ? (
            <TaskSources
              project={project.id}
              csrf={edit.csrf}
              disabled={locked}
              onChanged={() => reload('task-sources')}
            />
          ) : (
            needsRepository
          )}
        </>
      ),
    },
  ]
  return (
    <div>
      <PanelHeading
        kind="Project"
        name={project.name || project.repository || project.id}
        archived={!!project.archived_at}
        actions={
          <button
            className={ui.primary}
            disabled={locked || !ready}
            onClick={() => onOpen('/tasks')}
          >
            Open tasks
          </button>
        }
      >
        {organization.name} /{' '}
        {project.repository.replace('https://github.com/', '') || 'no repository linked'}
      </PanelHeading>
      <Tabs
        label="Project settings"
        tabs={tabs}
        active={tabs.some((item) => item.id === tab) ? tab! : 'overview'}
        onChange={onTab}
      />
    </div>
  )
}
