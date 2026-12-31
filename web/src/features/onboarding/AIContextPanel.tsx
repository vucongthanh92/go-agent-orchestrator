import { EmptyState } from '../../components/States'
import ui from '../../components/ui.module.css'

export function AIContextPanel() {
  return (
    <>
      <EmptyState title="Project AI context is not stored yet">
        <p>
          The server has no place to save versioned instructions for a project, so there is nothing
          to edit here.
        </p>
      </EmptyState>
      <section className={ui.card}>
        <h2>What it will hold</h2>
        <ul>
          <li>Architecture, tech stack and business background</li>
          <li>Conventions, scope limits and test expectations</li>
        </ul>
        <p>
          Every planning step and run will keep the exact version it used. Context never overrides
          policy, and it must not contain secrets.
        </p>
      </section>
    </>
  )
}
