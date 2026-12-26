import { Link, useParams } from 'react-router'
import { GovernanceInspector } from '../components/GovernanceInspector'
import { PipelineStep } from '../components/PipelineStep'
import { usePreviewRun } from '../features/runs/usePreviewRun'
import styles from '../components/Workspace.module.css'

export function RunPage() {
  const { runId = '' } = useParams()
  const query = usePreviewRun(runId)
  if (query.isPending)
    return (
      <p role="status" className={styles.pageNotice}>
        Loading preview…
      </p>
    )
  if (query.isError)
    return (
      <section className={styles.pageNotice}>
        <h1>Preview run not found</h1>
        <p>This foundation contains one synthetic fixture, not a live run directory.</p>
        <Link to="/">Return to workspace</Link>
      </section>
    )
  const run = query.data
  const reservedAndUsed = run.quota.used + run.quota.reserved
  return (
    <div className={styles.runLayout}>
      <section className={styles.pipeline} aria-labelledby="run-title">
        <Link className={styles.breadcrumb} to="/">
          Workspace
        </Link>
        <span className={styles.muted}> / Run preview</span>
        <header className={styles.runHeader}>
          <p className={styles.eyebrow}>Runs &amp; gates · synthetic fixture</p>
          <h1 id="run-title">{run.title}</h1>
          <p className={styles.muted}>Five roles. Three human decisions. One controlled path.</p>
          <div className={styles.runMeta}>
            <code>{run.id}</code>
            <span>{run.repository}</span>
            <span>CI: not connected</span>
          </div>
        </header>
        <div className={styles.previewNote}>
          <strong>Awaiting plan review — preview only</strong>
          <p>
            The sample shows what a governed run will look like. Current versions, digests and lease
            state must come from the API.
          </p>
        </div>
        <div className={styles.sectionHeading}>
          <h2>Workspace pipeline</h2>
          <span className={styles.muted}>01 / 05 stages</span>
        </div>
        <ol className={styles.timeline}>
          {run.steps.map((step, index) => (
            <PipelineStep key={step.id} step={step} order={index + 1} />
          ))}
        </ol>
        <section className={styles.quota} aria-labelledby="quota-heading">
          <div className={styles.sectionHeading}>
            <h2 id="quota-heading">Dispatch usage</h2>
            <span className={styles.muted}>Illustrative · not billing</span>
          </div>
          <label htmlFor="quota-progress">
            Used and reserved: {reservedAndUsed} / {run.quota.limit} units
          </label>
          <progress id="quota-progress" value={reservedAndUsed} max={run.quota.limit} />
          <p>
            {run.quota.used} used · {run.quota.reserved} reserved. Real usage remains server-owned.
          </p>
        </section>
      </section>
      <GovernanceInspector />
    </div>
  )
}
