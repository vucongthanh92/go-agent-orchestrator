import { Link } from 'react-router'
import { PageHeader } from '../components/PageHeader'
import { StatusBadge } from '../components/StatusBadge'
import ui from '../components/ui.module.css'

const meters = [
  {
    title: 'Dispatch quota',
    text: 'Units the orchestrator reserves and spends per project. The server enforces this limit, but the browser session cannot read it yet.',
  },
  {
    title: 'Provider-reported tokens',
    text: 'Only what a provider reports for a finished operation. A missing report means unknown, not zero.',
  },
  {
    title: 'Cost',
    text: 'The orchestrator does not measure or limit spending in money.',
  },
  {
    title: 'Subscription limits',
    text: 'Remaining allowance and reset times belong to the provider account. No provider account is connected here.',
  },
]

export function UsagePage() {
  return (
    <section className={ui.page}>
      <PageHeader title="Usage">
        Dispatch quota, provider tokens and cost are separate measures and are never added up.
      </PageHeader>
      <div className={ui.grid}>
        {meters.map((meter) => (
          <section className={ui.card} key={meter.title}>
            <div className={ui.sectionHeading}>
              <h2>{meter.title}</h2>
              <StatusBadge tone="neutral" label="Unavailable" />
            </div>
            <p>{meter.text}</p>
          </section>
        ))}
      </div>
      <p>
        <Link to="/preview/usage">See the layout with sample data</Link>
      </p>
    </section>
  )
}
