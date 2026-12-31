import { NavLink, useLocation, useMatch, useNavigate } from 'react-router'
import { previews } from '../../app/navigation'
import { useWorkspace } from './useWorkspace'
import styles from './Workspace.module.css'

// These sample screens keep the chosen sample project in the URL.
const scoped = (to: string) => ['/preview/tasks', '/preview/usage'].includes(to)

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
      <span className={styles.owner}>
        <span>Preview owner: {user.name}</span>
        <span>Preview · API not connected</span>
      </span>
      <nav className={styles.previewNav} aria-label="Synthetic preview">
        {previews.map(({ to, label }) => (
          <NavLink key={to} to={scoped(to) ? `${to}?project=${scope}` : to} end>
            {label}
          </NavLink>
        ))}
      </nav>
    </header>
  )
}
