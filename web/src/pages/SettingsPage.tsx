import styles from '../components/Workspace.module.css'

export function SettingsPage() {
  return (
    <section className={styles.documentPage}>
      <p className={styles.eyebrow}>Next integration slice</p>
      <h1>Policy &amp; access</h1>
      <p>
        This page is a route placeholder. It does not load tokens, edit policy or configure
        providers.
      </p>
      <div className={styles.previewNote}>
        <strong>API work comes first.</strong>
        <p>
          Organization/project discovery, authenticated reads and safe update contracts must be
          agreed before these controls become interactive.
        </p>
      </div>
      <p>
        The backend already guards membership, settings revisions and owner approvals. This frontend
        will use those contracts rather than reproduce authority in React.
      </p>
    </section>
  )
}
