import { useLocation, useMatch, useNavigate } from 'react-router'
import { useWorkspace } from './useWorkspace'
import styles from './Workspace.module.css'

export function WorkspaceSwitcher() {
  const { user, available, scope } = useWorkspace()
  const detail = useMatch('/preview/projects/:projectId/tasks/:taskId')
  const navigate = useNavigate()
  const { pathname } = useLocation()
  return (
    <header className={styles.switcher}>
      <strong>Synthetic preview</strong>
      <label>
        Project scope
        <select
          value={detail?.params.projectId ?? scope}
          onChange={(event) =>
            navigate(
              `${pathname === '/preview/usage' ? '/preview/usage' : '/preview/tasks'}?${new URLSearchParams({ project: event.target.value })}`,
            )
          }
        >
          <option value="all">All permitted projects</option>
          {available.map((project) => (
            <option key={project.id} value={project.id}>
              {project.organization} / {project.name}
            </option>
          ))}
          {!available.some((project) => project.id === (detail?.params.projectId ?? scope)) &&
            (detail?.params.projectId ?? scope) !== 'all' && (
              <option value={detail?.params.projectId ?? scope}>Unavailable project</option>
            )}
        </select>
      </label>
      <span>Sample data only, no real actions.</span>
      <span className={styles.owner}>
        <span>Preview owner: {user.name}</span>
        <span>Preview · API not connected</span>
      </span>
    </header>
  )
}
