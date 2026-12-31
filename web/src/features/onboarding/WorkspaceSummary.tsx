import type { Workspace } from './api'
import ui from '../../components/ui.module.css'

export function WorkspaceSummary({ workspace }: { workspace: Workspace }) {
  const active = (rows: { archived_at: string | null }[]) =>
    rows.filter((row) => !row.archived_at).length
  return (
    <section className={ui.card}>
      <h2>Workspace summary</h2>
      <dl className={ui.facts}>
        <dt>Active organizations</dt>
        <dd>{active(workspace.organizations)}</dd>
        <dt>Active projects</dt>
        <dd>{active(workspace.projects)}</dd>
        <dt>Members in local v1</dt>
        <dd>Owner only</dd>
      </dl>
    </section>
  )
}
