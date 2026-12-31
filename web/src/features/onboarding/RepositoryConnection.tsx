import type { Project } from './api'
import { PublishGrant } from './PublishGrant'
import { RepositoryLink } from './RepositoryLink'
import styles from '../../components/ui.module.css'

type Props = {
  project: Project
  csrf: string
  locked: boolean
  publishApp: boolean
  onRefresh: () => Promise<void>
  onOpenInbox: () => void
}

// Read access and the publish grant are separate permissions, so they are separate cards.
export function RepositoryConnection(props: Props) {
  const { project, csrf, locked, publishApp, onRefresh, onOpenInbox } = props
  const ready = Boolean(project.enabled && project.repository_id && !project.archived_at)
  return (
    <div className={styles.grid}>
      {project.archived_at ? (
        <section className={styles.card}>
          <h2>Archived project</h2>
          <p>{project.repository || project.name}</p>
          <p>Restore this project before selecting its Inbox or accepting new work.</p>
        </section>
      ) : project.repository_id ? (
        <section className={styles.card}>
          <h2>Repository connected</h2>
          <p>{project.repository}</p>
          <p>
            GitHub repository ID: {project.repository_id}. Source registration and signed forwarding
            are configured separately.
          </p>
          <button disabled={locked || !project.enabled} onClick={onOpenInbox}>
            Open project Inbox
          </button>
        </section>
      ) : (
        <RepositoryLink project={project} csrf={csrf} onLinked={onRefresh} />
      )}
      {ready && publishApp && (
        <PublishGrant
          project={project.id}
          csrf={csrf}
          configured={project.publish_grant_configured ?? false}
          disabled={locked}
          onChanged={onRefresh}
        />
      )}
      {ready && !publishApp && (
        <section className={styles.card}>
          <h2>GitHub publish grant</h2>
          <p>
            Publishing is a separate permission from repository read access. No publish app is
            configured on this appliance.
          </p>
        </section>
      )}
    </div>
  )
}
