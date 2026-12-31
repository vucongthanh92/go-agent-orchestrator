import type { ReactNode } from 'react'
import styles from './ui.module.css'

// One look for empty, unavailable and signed-out content.
export function EmptyState({ title, children }: { title: string; children?: ReactNode }) {
  return (
    <div className={styles.state}>
      <h2>{title}</h2>
      {children}
    </div>
  )
}

export function ErrorState({ message, onRetry }: { message: string; onRetry?: () => void }) {
  return (
    <div role="alert" className={styles.error}>
      {message}{' '}
      {onRetry && (
        <button className={styles.link} onClick={onRetry}>
          Try again
        </button>
      )}
    </div>
  )
}

export function Skeleton({ label }: { label: string }) {
  return (
    <div role="status" className={styles.skeleton}>
      {label}
      <span />
      <span />
      <span />
    </div>
  )
}
