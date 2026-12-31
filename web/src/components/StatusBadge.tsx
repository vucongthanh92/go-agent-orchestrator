import { Icon, type IconName } from './Icon'
import styles from './ui.module.css'

export type Tone = 'neutral' | 'active' | 'success' | 'attention' | 'danger'

const icons: Record<Tone, IconName> = {
  neutral: 'clock',
  active: 'dot',
  success: 'check',
  attention: 'alert',
  danger: 'cross',
}

// Every state has a color, an icon and a text label, so color is never the only signal.
export function StatusBadge({ tone, label }: { tone: Tone; label: string }) {
  return (
    <span className={`${styles.badge} ${styles[tone]}`}>
      <Icon name={icons[tone]} />
      {label}
    </span>
  )
}
