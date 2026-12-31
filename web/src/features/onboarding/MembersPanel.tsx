import { StatusBadge } from '../../components/StatusBadge'
import ui from '../../components/ui.module.css'

const planned = [
  ['Project Lead', 'Reviews how a ticket is split and approves tasks under policy.'],
  ['Member', 'Creates requests, reviews proposals and follows permitted runs.'],
  ['Viewer', 'Reads permitted project data.'],
]

export function MembersPanel({ owner }: { owner: string }) {
  return (
    <>
      <p className={ui.warning}>
        Local v1 supports the owner only. Invitations and other roles need server-side authorization
        first.
      </p>
      <div className={`${ui.tableWrap} ${ui.spaced}`}>
        <table className={ui.table}>
          <thead>
            <tr>
              <th scope="col">Member</th>
              <th scope="col">Project role</th>
              <th scope="col">Status</th>
              <th scope="col">Permissions</th>
            </tr>
          </thead>
          <tbody>
            <tr>
              <th scope="row">
                {owner}
                <small>Current owner</small>
              </th>
              <td data-label="Project role">Owner</td>
              <td data-label="Status">
                <StatusBadge tone="success" label="Active" />
              </td>
              <td data-label="Permissions">Manage, approve, run</td>
            </tr>
          </tbody>
        </table>
      </div>
      <section className={ui.card}>
        <h2>Planned roles</h2>
        <ul className={ui.planned}>
          {planned.map(([role, text]) => (
            <li key={role}>
              <span>
                <strong>{role}</strong>
                {text}
              </span>
              <StatusBadge tone="neutral" label="Planned" />
            </li>
          ))}
        </ul>
        <p className={ui.small}>A member role is a person. It is not an AI role such as Planner.</p>
      </section>
    </>
  )
}
