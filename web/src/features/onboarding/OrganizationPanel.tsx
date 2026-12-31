import type { Organization } from './api'
import { PanelHeading } from './PanelHeading'
import { ResourceSettings, type EditProps } from './ResourceSettings'

export function OrganizationPanel({
  organization,
  ...edit
}: EditProps & { organization: Organization }) {
  return (
    <div>
      <PanelHeading
        kind="Organization"
        name={organization.name}
        archived={!!organization.archived_at}
      >
        An organization groups projects on this machine. It is not a GitHub organization.
      </PanelHeading>
      <ResourceSettings kind="organization" resource={organization} {...edit} />
    </div>
  )
}
