import { useSearchParams } from 'react-router'
import { members, permittedProjects } from './fixtures'

// One fixed preview owner until the backend supplies an authenticated session.
// URL parameters never select the current identity.
export function useWorkspace() {
  const [params] = useSearchParams()
  const user = members[0]
  const available = permittedProjects(user.id)
  const scope = params.get('project') ?? 'all'
  const validScope = scope === 'all' || available.some((project) => project.id === scope)
  function query(project = scope) {
    return `?${new URLSearchParams({ project })}`
  }
  return { user, available, scope, validScope, query }
}
