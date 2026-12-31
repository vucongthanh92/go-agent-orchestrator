import { useEffect, useRef, useState } from 'react'
import { NavLink, Outlet, useLocation } from 'react-router'
import { Icon } from '../components/Icon'
import { WorkspaceSwitcher } from '../features/workspace/WorkspaceSwitcher'
import { NavBadge } from './NavBadge'
import { sections } from './navigation'
import { TopBar } from './TopBar'
import styles from './AppShell.module.css'

export function AppShell() {
  const { pathname } = useLocation()
  const isPreview = pathname === '/preview' || pathname.startsWith('/preview/')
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
          <NavLink className={styles.brand} to="/workspace" aria-label="go-agent-orchestrator home">
            <img className={styles.mark} src="/favicon.svg" alt="" />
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
                  to={to}
                  title={collapsed ? label : undefined}
                  className={({ isActive }) => `${styles.navItem} ${isActive ? styles.active : ''}`}
                  onClick={() => setMenuOpen(false)}
                >
                  <Icon name={icon} />
                  <span className={styles.wide}>{label}</span>
                  {!isPreview && <NavBadge to={to} />}
                </NavLink>
              ))}
            </div>
          ))}
          <div className={styles.navFooter}>
            <NavLink
              to="/preview"
              title={collapsed ? 'Synthetic preview' : undefined}
              className={({ isActive }) => `${styles.navItem} ${isActive ? styles.active : ''}`}
              onClick={() => setMenuOpen(false)}
            >
              <Icon name="demo" />
              <span className={styles.wide}>Synthetic preview</span>
            </NavLink>
            <button
              className={styles.collapse}
              aria-expanded={!collapsed}
              aria-label={collapsed ? 'Expand sidebar' : 'Collapse sidebar'}
              onClick={() => setCollapsed((value) => !value)}
            >
              {collapsed ? '»' : '« Collapse sidebar'}
            </button>
          </div>
        </nav>
      </div>
      <div className={styles.column}>
        {/* Preview routes never mount TopBar or badges, so they never call the API. */}
        {isPreview ? <WorkspaceSwitcher /> : <TopBar />}
        <main ref={main} tabIndex={-1} id="workspace-content" className={styles.content}>
          <Outlet />
        </main>
      </div>
    </div>
  )
}
