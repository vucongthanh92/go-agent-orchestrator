import type { ReactNode } from 'react'
import { StatusBadge } from '../../components/StatusBadge'
import ui from '../../components/ui.module.css'

type Props = {
  kind: 'Organization' | 'Project'
  name: string
  archived: boolean
  children?: ReactNode
  actions?: ReactNode
}

export function PanelHeading({ kind, name, archived, children, actions }: Props) {
  return (
    <div className={ui.panelHeading}>
      <div>
        <h2>{name}</h2>
        <StatusBadge
          tone={archived ? 'neutral' : 'success'}
          label={`${kind} ${archived ? 'archived' : 'active'}`}
        />
        {children && <p>{children}</p>}
      </div>
      {actions && <div className={ui.actions}>{actions}</div>}
    </div>
  )
}
