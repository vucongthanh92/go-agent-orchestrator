import { Link } from 'react-router'
import { Icon } from '../../components/Icon'
import { PageHeader } from '../../components/PageHeader'
import { StatusBadge } from '../../components/StatusBadge'
import { previewRun, previewRuns } from '../../features/runs/preview'
import styles from '../../features/workspace/Workspace.module.css'
import ui from '../../components/ui.module.css'

export function PreviewPage() {
  return (
    <div className={ui.page}>
      <PageHeader title="Your work, with clear checkpoints">
        Create a demo task and walk through the workflow using synthetic data.
      </PageHeader>
      <p className={ui.actions}>
        <Link className={ui.primary} to="/preview/demo">
          Start interactive demo <Icon name="arrow" />
        </Link>
        <Link to={`/preview/runs/${previewRun.id}`}>Explore the run preview</Link>
        <Link to="/preview/tasks/mine">Open My Tasks</Link>
      </p>
      <section aria-labelledby="workspace-heading">
        <div className={ui.sectionHeading}>
          <h2 id="workspace-heading">A small workspace to begin with</h2>
          <span className={ui.small}>Illustrative data</span>
        </div>
        <div className={styles.stats}>
          <div>
            <span>Sample runs</span>
            <strong>02</strong>
            <p>Two stages of one fixture</p>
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
        <div className={styles.list}>
          {previewRuns.map((run) => (
            <article className={styles.task} key={run.id}>
              <div>
                <h3>
                  <Link to={`/preview/runs/${run.id}`}>{run.title}</Link>
                </h3>
                <p>Credit fixture · preview. {run.next}</p>
              </div>
              <StatusBadge tone={run.tone} label={run.label} />
            </article>
          ))}
        </div>
      </section>
    </div>
  )
}
