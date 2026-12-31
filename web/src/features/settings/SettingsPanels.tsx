import { Link } from 'react-router'
import { StatusBadge } from '../../components/StatusBadge'
import ui from '../../components/ui.module.css'

// The server has no endpoint for application settings yet. These panels state what is
// true today and mark the rest as planned, so nothing here can be saved.

export function GeneralSettings() {
  return (
    <section className={ui.card}>
      <h2>General</h2>
      <dl className={ui.facts}>
        <dt>Mode</dt>
        <dd>Local, one owner</dd>
        <dt>Address</dt>
        <dd>{window.location.origin}</dd>
        <dt>Time zone</dt>
        <dd>{Intl.DateTimeFormat().resolvedOptions().timeZone}, from this browser</dd>
        <dt>Project settings</dt>
        <dd>
          <Link to="/workspace">Open Workspace</Link>
        </dd>
      </dl>
    </section>
  )
}

const events = [
  ['Human approval required', 'Plan, frozen tests or draft publication.'],
  ['Run blocked or provider limit reached', 'Needs a person, failed or quarantined.'],
  ['Draft PR created', 'Ready for final review on GitHub.'],
]

export function NotificationSettings() {
  return (
    <section className={ui.card}>
      <div className={ui.sectionHeading}>
        <h2>Slack</h2>
        <StatusBadge tone="neutral" label="Planned" />
      </div>
      <p>
        This installation sends no notifications. A later version can post these events to one
        channel you choose, with the credential kept on the server.
      </p>
      <ul className={ui.planned}>
        {events.map(([title, text]) => (
          <li key={title}>
            <span>
              <strong>{title}</strong>
              {text}
            </span>
            <StatusBadge tone="neutral" label="Planned" />
          </li>
        ))}
      </ul>
    </section>
  )
}

export function RuntimeSettings() {
  return (
    <section className={ui.card}>
      <h2>Runtime &amp; storage</h2>
      <dl className={ui.facts}>
        <dt>Agent runtime</dt>
        <dd>Status unavailable in the browser</dd>
        <dt>Artifact storage</dt>
        <dd>Size unavailable in the browser</dd>
        <dt>Database</dt>
        <dd>PostgreSQL inside the appliance, in its own Docker volume</dd>
      </dl>
      <p>The appliance hands tasks off without running an agent unless you enable a runner.</p>
    </section>
  )
}

export function BackupSettings() {
  return (
    <section className={ui.card}>
      <h2>Backup &amp; restore</h2>
      <p>
        There is no backup action in the browser yet. The appliance keeps its data in two Docker
        volumes, one for the database and one for its state and encryption key.
      </p>
      <p>Back up both together. Saved credentials cannot be read without the matching key.</p>
    </section>
  )
}

export function AppearanceSettings() {
  return (
    <section className={ui.card}>
      <h2>Appearance</h2>
      <dl className={ui.facts}>
        <dt>Theme</dt>
        <dd>Light</dd>
        <dt>Dark theme</dt>
        <dd>
          <StatusBadge tone="neutral" label="Planned" />
        </dd>
      </dl>
    </section>
  )
}
