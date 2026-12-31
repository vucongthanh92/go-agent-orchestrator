import { StatusBadge } from '../../components/StatusBadge'
import { EditName } from './EditName'
import { LifecycleControl } from './LifecycleControl'
import type { Organization, Project } from './api'
import styles from '../../components/ui.module.css'

type Props = {
  kind: 'organization' | 'project'
  resource: Organization | Project
  csrf: string
  busy: boolean
  editing: string | null
  onEditing: (form: string | null) => void
  onRefresh: () => Promise<void>
}

// Name and archive controls are the same for organizations and projects.
export function ResourceSettings(props: Props) {
  const { kind, resource, csrf, busy, editing, onEditing, onRefresh } = props
  const title = kind === 'organization' ? 'Organization' : 'Project'
  const nameForm = `name-${kind}`
  const lifecycleForm = `lifecycle-${kind}`
  const blockedBy = (form: string) => busy || (editing !== null && editing !== form)
  return (
    <section className={styles.card}>
      <div className={styles.sectionHeading}>
        <h2>{resource.name || resource.id}</h2>
        <StatusBadge
          tone={resource.archived_at ? 'neutral' : 'success'}
          label={`${title} ${resource.archived_at ? 'archived' : 'active'}`}
        />
      </div>
      <div className={styles.actions}>
        <EditName
          kind={kind}
          resource={resource}
          csrf={csrf}
          disabled={!!resource.archived_at || blockedBy(nameForm)}
          onEditing={(active) => onEditing(active ? nameForm : null)}
          onRefresh={onRefresh}
        />
        <LifecycleControl
          kind={kind}
          resource={resource}
          csrf={csrf}
          disabled={blockedBy(lifecycleForm)}
          onWorking={(active) => onEditing(active ? lifecycleForm : null)}
          onChanged={onRefresh}
        />
      </div>
    </section>
  )
}
