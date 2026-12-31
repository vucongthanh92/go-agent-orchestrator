import { StatusBadge } from '../../components/StatusBadge'
import { providers } from './providers'
import styles from './ProviderCards.module.css'

type Props = { selected: string; onSelect: (id: string) => void }

export function ProviderCards({ selected, onSelect }: Props) {
  return (
    <div className={styles.cards} role="group" aria-label="Providers">
      {providers.map((provider) => (
        <button
          key={provider.id}
          aria-pressed={selected === provider.id}
          onClick={() => onSelect(provider.id)}
        >
          <span className={styles.mark} aria-hidden="true">
            {provider.mark}
          </span>
          <span className={styles.name}>
            <strong>{provider.name}</strong>
            <small>{provider.adapter}</small>
          </span>
          <StatusBadge tone="neutral" label="Not verified" />
        </button>
      ))}
    </div>
  )
}
