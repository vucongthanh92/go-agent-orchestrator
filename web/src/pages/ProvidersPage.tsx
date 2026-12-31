import { Link } from 'react-router'
import { PageHeader } from '../components/PageHeader'
import { StatusBadge } from '../components/StatusBadge'
import ui from '../components/ui.module.css'

// Adapter notes come from docs/local-single-user-v1-plan.md. They are not a live check.
const providers = [
  {
    name: 'Codex',
    note: 'An offline adapter exists. The native tool contract is still open.',
  },
  {
    name: 'Claude Code',
    note: 'An offline adapter exists and a small native probe was recorded.',
  },
  {
    name: 'Gemini via Antigravity CLI (agy)',
    note: 'No adapter yet. The legacy Gemini CLI adapter does not count as agy support.',
  },
  {
    name: 'OpenCode',
    note: 'A pinned adapter exists for the synthetic flow. It needs a new check for release.',
  },
]
const roles = [
  ['Planner', 'Unavailable'],
  ['Test author', 'Unavailable'],
  ['Developer', 'Unavailable'],
  ['Reviewer', 'Unavailable'],
  ['Independent verifier', 'Trusted Go code in an offline container. Never an AI provider.'],
  ['Publisher', 'Trusted Go code. Never an AI provider.'],
]

export function ProvidersPage() {
  return (
    <section className={ui.page}>
      <PageHeader title="AI Providers">
        Providers are listed in integration order. That is not a fallback order, and nothing
        switches provider automatically.
      </PageHeader>
      <p className={ui.warning}>
        <strong>Provider status unavailable.</strong> The browser API has no provider checks yet.
        This page does not load tokens, edit policy or configure providers.
      </p>
      <div className={ui.grid}>
        {providers.map((provider, index) => (
          <section className={ui.card} key={provider.name}>
            <div className={ui.sectionHeading}>
              <h2>
                {index + 1}. {provider.name}
              </h2>
              <StatusBadge tone="neutral" label="Not verified" />
            </div>
            <p>{provider.note}</p>
            <dl className={ui.facts}>
              <dt>Sign-in</dt>
              <dd>Unavailable</dd>
              <dt>Last connection check</dt>
              <dd>Unavailable</dd>
              <dt>Native version</dt>
              <dd>Unavailable</dd>
              <dt>Models</dt>
              <dd>Unavailable</dd>
            </dl>
          </section>
        ))}
      </div>
      <h2>Role assignment</h2>
      <div className={ui.tableWrap}>
        <table className={ui.table}>
          <thead>
            <tr>
              <th scope="col">Role</th>
              <th scope="col">Provider and model</th>
            </tr>
          </thead>
          <tbody>
            {roles.map(([role, value]) => (
              <tr key={role}>
                <th scope="row">{role}</th>
                <td data-label="Provider and model">{value}</td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
      <p className={ui.small}>
        Assignments are fixed per task on the server. Organization, repository and execution
        settings are in <Link to="/settings">Settings</Link>.
      </p>
    </section>
  )
}
