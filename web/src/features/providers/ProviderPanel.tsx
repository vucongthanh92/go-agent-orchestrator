import { useState } from 'react'
import { EmptyState } from '../../components/States'
import { Tabs } from '../../components/Tabs'
import type { Provider } from './providers'
import ui from '../../components/ui.module.css'

export function ProviderPanel({ provider }: { provider: Provider }) {
  const [tab, setTab] = useState('models')
  const tabs = [
    {
      id: 'models',
      label: 'Models',
      content: (
        <EmptyState title="Model list unavailable">
          <p>
            Models appear here only after the server has verified this provider. No model names are
            assumed.
          </p>
        </EmptyState>
      ),
    },
    {
      id: 'connection',
      label: 'Connection',
      content: (
        <dl className={ui.facts}>
          <dt>Runtime adapter</dt>
          <dd>{provider.adapter}</dd>
          <dt>Credential</dt>
          <dd>Unavailable</dd>
          <dt>Native version</dt>
          <dd>Unavailable</dd>
          <dt>Last connection check</dt>
          <dd>Unavailable</dd>
        </dl>
      ),
    },
    {
      id: 'permissions',
      label: 'Permissions',
      content: (
        <p>
          Permissions come from the role, not from the provider. The server checks them for every
          attempt, and no provider can approve or publish.
        </p>
      ),
    },
  ]
  return (
    <section className={ui.card} aria-labelledby="provider-heading">
      <h2 id="provider-heading">
        {provider.name} / {provider.adapter}
      </h2>
      <p>{provider.note}</p>
      <Tabs label={`${provider.name} settings`} tabs={tabs} active={tab} onChange={setTab} />
    </section>
  )
}
