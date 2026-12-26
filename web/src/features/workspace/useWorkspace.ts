import { useSearchParams } from 'react-router'
import { members, permittedProjects } from './fixtures'

// Query parameters select a fixture persona, never an authenticated identity.
export function useWorkspace() {
  const [params] = useSearchParams()
  const user = members.find((member) => member.id === params.get('user')) ?? members[0]
  const available = permittedProjects(user.id)
  const scope = params.get('project') ?? 'all'
  const validScope = scope === 'all' || available.some((project) => project.id === scope)
  function query(project = scope) {
    return `?${new URLSearchParams({ user: user.id, project })}`
  }
  return { user, available, scope, validScope, query }
}
