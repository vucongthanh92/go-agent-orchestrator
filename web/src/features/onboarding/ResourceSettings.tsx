import { EditName } from './EditName'
import { LifecycleControl } from './LifecycleControl'
import type { Organization, Project } from './api'
import styles from '../../components/ui.module.css'

export type EditProps = {
  csrf: string
  busy: boolean
  editing: string | null
  onEditing: (form: string | null) => void
  onRefresh: () => Promise<void>
}
type Props = EditProps & {
  kind: 'organization' | 'project'
  resource: Organization | Project
}

// Name and archive controls are the same for organizations and projects.
export function ResourceSettings(props: Props) {
  const { kind, resource, csrf, busy, editing, onEditing, onRefresh } = props
  const nameForm = `name-${kind}`
  const lifecycleForm = `lifecycle-${kind}`
  const blockedBy = (form: string) => busy || (editing !== null && editing !== form)
  return (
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
  )
}
