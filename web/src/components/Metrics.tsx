import { Link } from 'react-router'
import styles from './ui.module.css'

export type Metric = { label: string; value: string; note?: string; to?: string }

// A value that is not a number, such as "Unavailable", is drawn smaller and muted.
export function Metrics({ items }: { items: Metric[] }) {
  return (
    <div className={styles.metrics}>
      {items.map(({ label, value, note, to }) => {
        const content = (
          <>
            <span>{label}</span>{' '}
            <strong className={/^\d/.test(value) ? undefined : styles.missing}>{value}</strong>
            {note && <small>{note}</small>}
          </>
        )
        return to ? (
          <Link key={label} to={to}>
            {content}
          </Link>
        ) : (
          <div key={label}>{content}</div>
        )
      })}
    </div>
  )
}
