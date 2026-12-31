import { useState } from 'react'
import styles from './ui.module.css'

// Shows a short form of a long identifier. The full value is in the title and is copied.
export function CopyValue({ value, label }: { value: string; label: string }) {
  const [result, setResult] = useState('')
  async function copy() {
    try {
      await navigator.clipboard.writeText(value)
      setResult('Copied')
    } catch {
      setResult('Copy failed')
    }
  }
  return (
    <button
      type="button"
      className={styles.chip}
      title={value}
      aria-label={`Copy ${label} ${value}`}
      onClick={() => void copy()}
      onBlur={() => setResult('')}
    >
      {value.length > 16 ? `${value.slice(0, 8)}…${value.slice(-4)}` : value}
      <span role="status" className={styles.copied}>
        {result}
      </span>
    </button>
  )
}
