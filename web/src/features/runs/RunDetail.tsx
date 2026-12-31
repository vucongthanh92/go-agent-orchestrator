import { useState, type ReactNode } from 'react'
import { CopyValue } from '../../components/CopyValue'
import { PageHeader } from '../../components/PageHeader'
import { StatusBadge } from '../../components/StatusBadge'
import { Tabs } from '../../components/Tabs'
import { GovernanceInspector } from './GovernanceInspector'
import { DiffViewer, EvidencePanel, LogPanel, PlanPanel, Unavailable } from './RunPanels'
import { WorkflowTimeline } from './WorkflowTimeline'
import type { RunDetailModel } from './types'
import styles from './Run.module.css'
import ui from '../../components/ui.module.css'

type Props = { run: RunDetailModel; breadcrumb: ReactNode; needsHuman?: boolean }

export function RunDetail({ run, breadcrumb, needsHuman = false }: Props) {
  const [tab, setTab] = useState('overview')
  const missing = (what: string) => <Unavailable kind={run.kind} what={what} />
  const tabs = [
    {
      id: 'overview',
      label: 'Overview',
      content: (
        <>
          <section className={ui.card} aria-labelledby="pipeline-heading">
            <h2 id="pipeline-heading">Workspace pipeline</h2>
            <WorkflowTimeline stages={run.stages} />
          </section>
          {run.quota && <DispatchUsage quota={run.quota} />}
        </>
      ),
    },
    {
      id: 'plan',
      label: 'Plan & Tests',
      content: run.plan ? <PlanPanel plan={run.plan} /> : missing('Plan and tests'),
    },
    {
      id: 'changes',
      label: 'Changes',
      content: run.changes ? <DiffViewer changes={run.changes} /> : missing('Changes'),
    },
    {
      id: 'logs',
      label: 'Logs',
      content: run.logs ? <LogPanel logs={run.logs} /> : missing('Logs'),
    },
    {
      id: 'evidence',
      label: 'Evidence',
      content: run.checks ? <EvidencePanel checks={run.checks} /> : missing('Evidence'),
    },
  ]
  return (
    <>
      <PageHeader
        title={run.title}
        breadcrumb={breadcrumb}
        actions={<StatusBadge tone={run.tone} label={run.label} />}
      />
      <dl className={styles.meta}>
        {run.facts.map((fact) => (
          <div key={fact.label}>
            <dt>{fact.label}</dt>
            <dd>
              {fact.copy ? (
                <CopyValue value={fact.value} label={fact.label.toLowerCase()} />
              ) : (
                fact.value
              )}
            </dd>
          </div>
        ))}
      </dl>
      {run.alert && (
        <div className={run.alert.tone === 'danger' ? ui.error : ui.warning}>
          <strong>{run.alert.title}</strong> <span>{run.alert.text}</span>
        </div>
      )}
      <div className={styles.layout}>
        <div className={styles.main}>
          <Tabs label="Run sections" tabs={tabs} active={tab} onChange={setTab} />
        </div>
        <GovernanceInspector
          kind={run.kind}
          gates={run.gates}
          next={run.next}
          needsHuman={needsHuman}
        />
      </div>
    </>
  )
}

function DispatchUsage({ quota }: { quota: NonNullable<RunDetailModel['quota']> }) {
  const total = quota.used + quota.reserved
  return (
    <section className={ui.card} aria-labelledby="quota-heading">
      <div className={ui.sectionHeading}>
        <h2 id="quota-heading">Dispatch usage</h2>
        <span className={ui.small}>Illustrative · not billing</span>
      </div>
      <label htmlFor="quota-progress">
        Used and reserved: {total} / {quota.limit} units
      </label>
      <progress id="quota-progress" value={total} max={quota.limit} />
      <p className={ui.small}>
        {quota.used} used · {quota.reserved} reserved. Real usage remains server-owned.
      </p>
    </section>
  )
}
