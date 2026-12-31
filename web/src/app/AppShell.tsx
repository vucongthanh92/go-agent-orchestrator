import { useEffect, useRef, useState } from 'react'
import { NavLink, Outlet, useLocation, useSearchParams } from 'react-router'
import { Icon } from '../components/Icon'
import { WorkspaceSwitcher } from '../features/workspace/WorkspaceSwitcher'
import { configuration, navigation, previews } from './navigation'
import { TopBar } from './TopBar'
import styles from './AppShell.module.css'

const sections = [
  { title: 'Work', items: navigation },
  { title: 'Configuration', items: configuration },
  { title: 'Synthetic preview', items: previews },
]

// Sample screens that keep the chosen sample project in the URL.
const scoped = ['/preview/tasks', '/preview/usage']

export function AppShell() {
  const { pathname } = useLocation()
  const isPreview = pathname === '/preview' || pathname.startsWith('/preview/')
  const [params] = useSearchParams()
  const sample = isPreview ? params.get('project') : null
  const [collapsed, setCollapsed] = useState(false)
  const [menuOpen, setMenuOpen] = useState(false)
  const main = useRef<HTMLElement>(null)
  const previousPath = useRef(pathname)
  // Move keyboard/screen-reader focus after navigation, not on initial load.
  useEffect(() => {
    if (previousPath.current !== pathname) main.current?.focus()
    previousPath.current = pathname
  }, [pathname])

  return (
    <div className={`${styles.shell} ${collapsed ? styles.collapsed : ''}`}>
      <a className={styles.skipLink} href="#workspace-content">
        Skip to content
      </a>
      <div className={styles.sidebar}>
        <div className={styles.brandRow}>
          <NavLink className={styles.brand} to="/" aria-label="go-agent-orchestrator home">
            <span className={styles.mark} aria-hidden="true">
              go
            </span>
            <span className={styles.wide}>
              <strong>go-agent-orchestrator</strong>
              <small>Local control plane</small>
            </span>
          </NavLink>
          <button
            className={styles.menuButton}
            aria-expanded={menuOpen}
            aria-controls="main-navigation"
            onClick={() => setMenuOpen((open) => !open)}
          >
            <Icon name="menu" />
            Menu
          </button>
        </div>
        <nav
          id="main-navigation"
          className={`${styles.nav} ${menuOpen ? styles.navOpen : ''}`}
          aria-label="Main navigation"
        >
          {sections.map(({ title, items }) => (
            <div key={title} className={styles.navSection}>
              <p className={styles.wide}>{title}</p>
              {items.map(({ to, label, icon }) => (
                <NavLink
                  key={to}
                  to={sample && scoped.includes(to) ? `${to}?project=${sample}` : to}
                  end={to === '/' || to === '/preview'}
                  title={collapsed ? label : undefined}
                  className={({ isActive }) => `${styles.navItem} ${isActive ? styles.active : ''}`}
                  onClick={() => setMenuOpen(false)}
                >
                  <Icon name={icon} />
                  <span className={styles.wide}>{label}</span>
                </NavLink>
              ))}
            </div>
          ))}
          <button
            className={styles.collapse}
            aria-expanded={!collapsed}
            aria-label={collapsed ? 'Expand sidebar' : 'Collapse sidebar'}
            onClick={() => setCollapsed((value) => !value)}
          >
            {collapsed ? '»' : '« Collapse'}
          </button>
        </nav>
      </div>
      <div className={styles.column}>
        {/* Preview routes never mount TopBar, so they never call the API. */}
        {isPreview ? <WorkspaceSwitcher /> : <TopBar />}
        <main ref={main} tabIndex={-1} id="workspace-content" className={styles.content}>
          <Outlet />
        </main>
      </div>
    </div>
  )
}
