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
        <p>Explore a read-only run while we prepare the authenticated connection to the Go API.</p>
        <Link className={styles.primaryLink} to={`/runs/${previewRun.id}`}>
          Explore the run preview <Icon name="arrow" />
        </Link>
      </header>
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
      <section className={styles.nextSteps} aria-labelledby="next-heading">
        <p className={styles.eyebrow}>Build it, understand it</p>
        <h2 id="next-heading">Small components. Visible boundaries.</h2>
        <p>
          The shell introduces components, props, routes and query state. The Go backend continues
          to own every approval and execution decision.
        </p>
        <Link className={styles.inlineLink} to="/learn">
          Start the React learning path <Icon name="arrow" />
        </Link>
      </section>
    </div>
  )
}
