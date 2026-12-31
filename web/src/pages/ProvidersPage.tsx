import { useState } from 'react'
import { PageHeader } from '../components/PageHeader'
import { ProviderCards } from '../features/providers/ProviderCards'
import { ProviderPanel } from '../features/providers/ProviderPanel'
import { providers, roles } from '../features/providers/providers'
import ui from '../components/ui.module.css'

export function ProvidersPage() {
  const [selected, setSelected] = useState(providers[0].id)
  const provider = providers.find((row) => row.id === selected)!
  return (
    <section className={ui.page}>
      <PageHeader title="AI Providers">
        Provider connections, their models and the role each one plays.
      </PageHeader>
      <p className={ui.warning}>
        <strong>Provider status unavailable.</strong> The browser API has no provider checks yet.
        This page does not load tokens, edit policy or configure providers.
      </p>
      <ProviderCards selected={selected} onSelect={setSelected} />
      <p className={`${ui.small} ${ui.spaced}`}>
        This is the integration order, not a fallback order. Nothing switches provider
        automatically.
      </p>
      <ProviderPanel key={provider.id} provider={provider} />
      <section className={ui.card}>
        <h2>Project role assignments</h2>
        <p>Assignments are fixed per task on the server. The browser cannot read them yet.</p>
        <div className={ui.tableWrap}>
          <table className={ui.table}>
            <thead>
              <tr>
                <th scope="col">Role</th>
                <th scope="col">Provider and model</th>
                <th scope="col">Mode</th>
              </tr>
            </thead>
            <tbody>
              {roles.map(({ role, mode, llm }) => (
                <tr key={role}>
                  <th scope="row">{role}</th>
                  <td data-label="Provider and model">
                    {llm ? 'Unavailable' : 'Trusted Go code, never an AI provider'}
                  </td>
                  <td data-label="Mode">{mode}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      </section>
    </section>
  )
}
