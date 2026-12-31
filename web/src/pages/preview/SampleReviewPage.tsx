import { Fragment, useState } from 'react'
import { Link } from 'react-router'
import { PageHeader } from '../../components/PageHeader'
import { StatusBadge } from '../../components/StatusBadge'
import { proposal } from '../../features/review/sample'
import ui from '../../components/ui.module.css'

export function SampleReviewPage() {
  const [chosen, setChosen] = useState(proposal.tasks.map((task) => task.id))
  const toggle = (id: string) =>
    setChosen((ids) => (ids.includes(id) ? ids.filter((other) => other !== id) : [...ids, id]))
  return (
    <section className={ui.page}>
      <PageHeader
        title={`Tasks from ${proposal.ticket}`}
        breadcrumb={<Link to="/preview/tasks">Sample tasks</Link>}
      >
        {proposal.title}. A sample of the planned review step.
      </PageHeader>
      <p className={ui.warning}>
        <strong>Planned, not built.</strong> The server cannot split a ticket into tasks or record
        this approval yet. Nothing here is saved.
      </p>
      <div className={ui.split}>
        <div>
          <section className={ui.card}>
            <h2>Source ticket and planner assessment</h2>
            <p>{proposal.request}</p>
            <dl className={ui.facts}>
              {proposal.facts.map(([label, value]) => (
                <Fragment key={label}>
                  <dt>{label}</dt>
                  <dd>{value}</dd>
                </Fragment>
              ))}
            </dl>
          </section>
          <section className={ui.card}>
            <h2>Proposed tasks</h2>
            <div className={ui.tableWrap}>
              <table className={ui.table}>
                <thead>
                  <tr>
                    <th scope="col">Task</th>
                    <th scope="col">Acceptance</th>
                    <th scope="col">Points</th>
                    <th scope="col">Priority</th>
                  </tr>
                </thead>
                <tbody>
                  {proposal.tasks.map((task) => (
                    <tr key={task.id}>
                      <th scope="row">
                        {task.id}
                        <small>{task.title}</small>
                      </th>
                      <td data-label="Acceptance">{task.acceptance}</td>
                      <td data-label="Points">{task.points}</td>
                      <td data-label="Priority">
                        <StatusBadge {...task.priority} />
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          </section>
        </div>
        <aside aria-label="Human review">
          <section className={ui.card}>
            <h2>Human review</h2>
            <StatusBadge tone="attention" label="Awaiting human approval" />
            {proposal.tasks.map((task) => (
              <label className={ui.confirm} key={task.id}>
                <input
                  type="checkbox"
                  checked={chosen.includes(task.id)}
                  onChange={() => toggle(task.id)}
                />
                {task.id}, {task.points} {task.points === 1 ? 'point' : 'points'}
              </label>
            ))}
            <div className={ui.actions}>
              <button className={ui.primary} disabled>
                Approve {chosen.length} {chosen.length === 1 ? 'task' : 'tasks'}
              </button>
              <button disabled>Request changes</button>
              <button disabled>Reject</button>
            </div>
            <p className={ui.small}>
              Approval will make a task eligible to run. It will never start a run by itself.
            </p>
          </section>
          <section className={ui.card}>
            <h2>Estimation guide</h2>
            <p>
              1 trivial, 2 small, 3 moderate, 5 complex, 8 split or justify. Points measure
              complexity, not hours or priority.
            </p>
          </section>
        </aside>
      </div>
    </section>
  )
}
