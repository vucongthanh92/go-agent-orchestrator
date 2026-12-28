import { useEffect, useRef } from 'react'
import { NavLink, Outlet, useLocation } from 'react-router'
import { WorkspaceSwitcher } from '../features/workspace/WorkspaceSwitcher'
import { useWorkspace } from '../features/workspace/useWorkspace'
import { Icon } from '../components/Icon'
import styles from './AppShell.module.css'

const navigation = [
  { to: '/', label: 'Workspace', icon: 'workspace' },
  { to: '/my-tasks', label: 'My Tasks', icon: 'workspace' },
  { to: '/tasks', label: 'Project tasks', icon: 'pipeline' },
  { to: '/inbox', label: 'Issue Inbox', icon: 'pipeline' },
  { to: '/usage', label: 'Tokens & budgets', icon: 'settings' },
  { to: '/demo', label: 'Interactive demo', icon: 'pipeline' },
  { to: '/runs/preview-credit-01', label: 'Runs & gates', icon: 'pipeline' },
  { to: '/settings', label: 'Policy & access', icon: 'settings' },
] as const

export function AppShell() {
  const { pathname } = useLocation()
  const isLocal = ['/', '/inbox', '/login', '/onboarding'].includes(pathname)
  const localContext = pathname === '/inbox' ? 'Issue intake' : 'Workspace Management'
  const { query } = useWorkspace()
  const main = useRef<HTMLElement>(null)
  const previousPath = useRef(pathname)
  // Move keyboard/screen-reader focus after navigation, not on initial load.
  useEffect(() => {
    if (previousPath.current !== pathname) main.current?.focus()
    previousPath.current = pathname
  }, [pathname])

  return (
    <div className={styles.shell}>
      <a className={styles.skipLink} href="#workspace-content">
        Skip to content
      </a>
      <header className={styles.topbar}>
        <NavLink className={styles.brand} to="/" aria-label="go-agent-orchestrator home">
          <span className={styles.mark} aria-hidden="true">
            go
          </span>
          <span>
            <strong>go-agent-orchestrator</strong>
            <small>LOCAL WORKSPACE · HUMAN GOVERNANCE</small>
          </span>
        </NavLink>
        <span className={styles.context}>
          Personal workspace <span aria-hidden="true">/</span>{' '}
          {isLocal ? localContext : 'Multi-project preview'}
        </span>
        <span className={styles.connection}>
          {isLocal ? 'Local workspace · session checked on page' : 'Preview · API not connected'}
        </span>
      </header>
      <div className={styles.previewBanner}>
        <strong>{isLocal ? 'Local workspace' : 'Synthetic preview'}</strong>
        <span>
          {isLocal
            ? 'Workspace Management and Inbox use the local API. Demo screens use labeled sample data.'
            : 'Sample data only. No model calls, real approvals or publication.'}
        </span>
      </div>
      {!isLocal && <WorkspaceSwitcher />}
      <div className={styles.workspace}>
        <nav className={styles.sidebar} aria-label="Main navigation">
          <p className={styles.navHeading}>Your workspace</p>
          <div className={styles.navLinks}>
            {navigation.map(({ to, label, icon }) => (
              <NavLink
                key={to}
                to={
                  to === '/tasks' || to === '/my-tasks' || to === '/usage' ? `${to}${query()}` : to
                }
                end={to === '/'}
                className={({ isActive }) => `${styles.navItem} ${isActive ? styles.active : ''}`}
              >
                <Icon name={icon} />
                {label}
              </NavLink>
            ))}
          </div>
          <div className={styles.sidebarNote}>
            <span>LOCAL BY DESIGN</span>
            <p>A calm place to review each step before work moves forward.</p>
            <small>Web foundation · issue #34</small>
          </div>
        </nav>
        <main ref={main} tabIndex={-1} id="workspace-content" className={styles.content}>
          <Outlet />
        </main>
      </div>
    </div>
  )
}
