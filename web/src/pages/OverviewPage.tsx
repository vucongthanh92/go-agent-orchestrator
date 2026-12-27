import { Link } from 'react-router'
import { previewRun } from '../features/runs/preview'
import { Icon } from '../components/Icon'
import styles from '../components/Workspace.module.css'

export function OverviewPage() {
  return (
    <div className={styles.overview}>
      <header className={styles.hero}>
        <p className={styles.eyebrow}>A foundation for your local control plane</p>
        <h1>
          Your work, with
          <br />
          <em>clear checkpoints.</em>
        </h1>
        <p>Create a demo task and walk through the workflow using synthetic data.</p>
        <Link className={styles.primaryLink} to="/demo">
          Start interactive demo <Icon name="arrow" />
        </Link>
        <p>
          <Link className={styles.inlineLink} to={`/runs/${previewRun.id}`}>
            Explore the run preview
          </Link>
        </p>
      </header>
      <p>
        <Link className={styles.primaryLink} to="/my-tasks">
          Open My Tasks <Icon name="arrow" />
        </Link>
      </p>
      <section aria-labelledby="workspace-heading">
        <div className={styles.sectionHeading}>
          <h2 id="workspace-heading">A small workspace to begin with</h2>
          <span className={styles.muted}>Illustrative data</span>
        </div>
        <div className={styles.metrics}>
          <div>
            <span>Sample runs</span>
            <strong>01</strong>
            <p>One fixture, five roles</p>
          </div>
          <div>
            <span>Owner approval gates</span>
            <strong>03</strong>
            <p>Plan · tests · publication</p>
          </div>
          <div>
            <span>Live connections</span>
            <strong>00</strong>
            <p>Credentials are not loaded</p>
          </div>
        </div>
        <Link className={styles.runLink} to={`/runs/${previewRun.id}`}>
          <div>
            <span className={styles.eyebrow}>Credit fixture · preview</span>
            <h3>{previewRun.title}</h3>
            <p>Planner proposal · awaiting owner review</p>
          </div>
          <Icon name="arrow" />
        </Link>
      </section>
    </div>
  )
}
