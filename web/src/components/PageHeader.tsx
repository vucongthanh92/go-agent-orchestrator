import type { ReactNode } from 'react'
import styles from './ui.module.css'

type Props = { title: string; children?: ReactNode; actions?: ReactNode; breadcrumb?: ReactNode }

export function PageHeader({ title, children, actions, breadcrumb }: Props) {
  return (
    <header className={styles.pageHeader}>
      <div>
        {breadcrumb && <span className={styles.breadcrumb}>{breadcrumb}</span>}
        <h1>{title}</h1>
        {children && <p>{children}</p>}
      </div>
      {actions && <div className={styles.actions}>{actions}</div>}
    </header>
  )
}
