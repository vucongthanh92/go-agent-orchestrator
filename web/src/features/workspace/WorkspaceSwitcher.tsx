import { useLocation, useMatch, useNavigate } from 'react-router'
import { useWorkspace } from './useWorkspace'
import styles from './Workspace.module.css'

export function WorkspaceSwitcher() {
  const { user, available, scope } = useWorkspace()
  const detail = useMatch('/projects/:projectId/tasks/:taskId')
  const navigate = useNavigate()
  const { pathname } = useLocation()
  return (
    <div className={styles.switcher}>
      <span>Preview owner: {user.name}</span>
      <label>
        Project scope
        <select
          value={detail?.params.projectId ?? scope}
          onChange={(event) =>
            navigate(
              `${pathname === '/usage' ? '/usage' : '/tasks'}?${new URLSearchParams({ project: event.target.value })}`,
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
      <span>Synthetic preview · sign-in not connected</span>
    </div>
  )
}
