import { useState, type ReactNode } from 'react'
import type { Project, Workspace } from './api'
import styles from './OrganizationTree.module.css'
import ui from '../../components/ui.module.css'

type Props = {
  workspace: Workspace
  selected: string | undefined
  locked: boolean
  onManageOrganization: (id: string) => void
  onManageProject: (id: string) => void
  onOpenTasks: (id: string) => void
  children: ReactNode
}

export function OrganizationTree({ workspace, selected, locked, children, ...on }: Props) {
  const [closed, setClosed] = useState<string[]>([])
  const [showArchived, setShowArchived] = useState(false)
  const shown = (row: { archived_at: string | null }) => showArchived || !row.archived_at
  const toggle = (id: string) =>
    setClosed((ids) => (ids.includes(id) ? ids.filter((other) => other !== id) : [...ids, id]))

  return (
    <section className={ui.card} aria-labelledby="organizations">
      <h2 id="organizations">Organizations</h2>
      <ul className={styles.tree}>
        {workspace.organizations.filter(shown).map((org) => {
          const projects = workspace.projects.filter((row) => row.org_id === org.id && shown(row))
          const open = !closed.includes(org.id)
          return (
            <li key={org.id}>
              <div className={`${styles.row} ${selected === org.id ? styles.selected : ''}`}>
                <button
                  className={styles.organization}
                  aria-expanded={open}
                  onClick={() => toggle(org.id)}
                >
                  <span aria-hidden="true">{open ? '▾' : '▸'}</span>
                  <strong>{org.name}</strong>
                  <small>
                    {projects.length} {projects.length === 1 ? 'project' : 'projects'}
                    {org.archived_at && ', archived'}
                  </small>
                </button>
                <Manage
                  name={org.name}
                  locked={locked}
                  onClick={() => on.onManageOrganization(org.id)}
                />
              </div>
              {open && (
                <ul>
                  {projects.map((project) => {
                    const name = project.name || project.repository || project.id
                    return (
                      <li
                        key={project.id}
                        className={`${styles.row} ${selected === project.id ? styles.selected : ''}`}
                      >
                        <button
                          className={styles.project}
                          disabled={locked || !usable(project)}
                          title={usable(project) ? `Open tasks of ${name}` : undefined}
                          onClick={() => on.onOpenTasks(project.id)}
                        >
                          {name}
                          {!usable(project) && <small>{reason(project)}</small>}
                        </button>
                        <Manage
                          name={name}
                          locked={locked}
                          onClick={() => on.onManageProject(project.id)}
                        />
                      </li>
                    )
                  })}
                </ul>
              )}
            </li>
          )
        })}
      </ul>
      <label className={ui.confirm}>
        <input
          type="checkbox"
          checked={showArchived}
          onChange={(event) => setShowArchived(event.target.checked)}
        />
        Show archived workspaces
      </label>
      <div className={ui.actions}>{children}</div>
      <p className={`${ui.small} ${styles.hint}`}>
        A project name opens its tasks. Manage opens its settings.
      </p>
    </section>
  )
}

const usable = (project: Project) =>
  Boolean(project.enabled && project.repository_id && !project.archived_at)

function reason(project: Project) {
  if (project.archived_at) return 'Archived'
  return project.repository_id ? 'Disabled' : 'No repository'
}

type ManageProps = { name: string; locked: boolean; onClick: () => void }

function Manage({ name, locked, onClick }: ManageProps) {
  return (
    <button className={ui.link} disabled={locked} aria-label={`Manage ${name}`} onClick={onClick}>
      Manage
    </button>
  )
}
