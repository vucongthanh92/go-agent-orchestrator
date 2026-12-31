import { useId, useState, type KeyboardEvent, type ReactNode } from 'react'
import styles from './ui.module.css'

export type Tab = { id: string; label: string; content: ReactNode }
type Props = { label: string; tabs: Tab[]; active: string; onChange: (id: string) => void }

export function Tabs({ label, tabs, active, onChange }: Props) {
  const prefix = useId()
  const [visited, setVisited] = useState([active])
  // Opened panels stay mounted but hidden. A form with an unconfirmed request keeps
  // its frozen input and idempotency key while the owner looks at another tab.
  if (!visited.includes(active)) setVisited([...visited, active])

  function move(event: KeyboardEvent<HTMLDivElement>) {
    const index = tabs.findIndex((tab) => tab.id === active)
    const target = {
      ArrowRight: (index + 1) % tabs.length,
      ArrowLeft: (index - 1 + tabs.length) % tabs.length,
      Home: 0,
      End: tabs.length - 1,
    }[event.key]
    if (target === undefined) return
    event.preventDefault()
    onChange(tabs[target].id)
    document.getElementById(`${prefix}-tab-${tabs[target].id}`)?.focus()
  }

  return (
    <>
      <div className={styles.tabs} role="tablist" aria-label={label} onKeyDown={move}>
        {tabs.map((tab) => (
          <button
            key={tab.id}
            type="button"
            role="tab"
            id={`${prefix}-tab-${tab.id}`}
            className={styles.tab}
            aria-selected={tab.id === active}
            aria-controls={`${prefix}-panel-${tab.id}`}
            tabIndex={tab.id === active ? 0 : -1}
            onClick={() => onChange(tab.id)}
          >
            {tab.label}
          </button>
        ))}
      </div>
      {tabs.map((tab) => (
        <div
          key={tab.id}
          role="tabpanel"
          id={`${prefix}-panel-${tab.id}`}
          aria-labelledby={`${prefix}-tab-${tab.id}`}
          hidden={tab.id !== active}
        >
          {visited.includes(tab.id) && tab.content}
        </div>
      ))}
    </>
  )
}
