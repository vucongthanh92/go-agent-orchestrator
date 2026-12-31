import { Link } from 'react-router'
import { Metrics } from '../components/Metrics'
import { PageHeader } from '../components/PageHeader'
import { EmptyState } from '../components/States'
import ui from '../components/ui.module.css'

// The browser session has no usage endpoint yet, so every number here is unavailable.
export function UsagePage() {
  return (
    <section className={ui.page}>
      <PageHeader
        title="Usage"
        actions={
          <Link className={ui.button} to="/preview/usage">
            See the layout with sample data
          </Link>
        }
      >
        Token use, provider quotas, local budgets and other costs. They are never added together.
      </PageHeader>
      <Metrics
        items={[
          { label: 'Reported tokens', value: 'Unavailable', note: 'Only what a provider reports' },
          { label: 'Estimated API cost', value: 'Unavailable', note: 'Not measured today' },
          { label: 'Provider quota', value: 'Unknown', note: 'Held by the provider account' },
          { label: 'Dispatch budget', value: 'Unavailable', note: 'Enforced by the server' },
        ]}
      />
      <div className={ui.split}>
        <div>
          <section className={ui.card}>
            <h2>Token usage over time</h2>
            <EmptyState title="No usage data in the browser yet">
              <p>The server records usage per run, but the browser session cannot read it.</p>
            </EmptyState>
          </section>
          <section className={ui.card}>
            <h2>Breakdown</h2>
            <p>
              Usage by provider and model, project, role, and task or run will appear here with its
              source and time.
            </p>
          </section>
        </div>
        <div>
          <section className={ui.card}>
            <h2>Limits &amp; resets</h2>
            <dl className={ui.facts}>
              <dt>Provider quota</dt>
              <dd>Unknown, reset unknown</dd>
              <dt>Local dispatch budget</dt>
              <dd>Unavailable</dd>
              <dt>Project cost ceiling</dt>
              <dd>Not supported</dd>
            </dl>
            <p className={ui.small}>
              Unknown is not zero. A provider quota is separate from the local budget.
            </p>
          </section>
          <section className={ui.card}>
            <h2>Other costs</h2>
            <dl className={ui.facts}>
              <dt>Subscription fees</dt>
              <dd>Not recorded</dd>
              <dt>Docker runtime</dt>
              <dd>Local, not metered</dd>
              <dt>Artifact storage</dt>
              <dd>Unavailable</dd>
            </dl>
          </section>
        </div>
      </div>
    </section>
  )
}
