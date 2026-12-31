import { vi } from 'vitest'

// A small stand-in for the browser API with two projects. Records which paths were read.
export const alpha = '00000000-0000-4000-8000-0000000000a1'
export const beta = '00000000-0000-4000-8000-0000000000b2'
const project = (id: string, name: string, extra = {}) => ({
  id,
  org_id: 'org-1',
  name,
  name_version: 0,
  archived_at: null,
  lifecycle_version: 0,
  repository: `https://github.com/fixture/${name.toLowerCase()}`,
  enabled: true,
  repository_id: 701,
  ...extra,
})
export const run = (id: string, state: string, extra = {}) => ({
  run_id: id,
  state,
  stop_reason: null,
  base_sha: 'b'.repeat(40),
  ...extra,
})
export const task = (id: string, ...runs: ReturnType<typeof run>[]) => ({
  id,
  created_at: '2026-12-28T00:00:00Z',
  runs,
})
type Task = ReturnType<typeof task>

export function liveApi(
  options: {
    active?: string | null
    tasks?: Record<string, Task[]>
    titles?: Record<string, string>
    fail?: (path: string) => boolean
  } = {},
) {
  let active = options.active === undefined ? alpha : options.active
  let signedIn = true
  const calls: { path: string; init?: RequestInit }[] = []
  vi.spyOn(globalThis, 'fetch').mockImplementation(async (input, init) => {
    const path = String(input).replace('/v1/ui/', '')
    calls.push({ path, init })
    const reply = (body: unknown, status = 200) => new Response(JSON.stringify(body), { status })
    if (options.fail?.(path)) return reply({}, 503)
    if (path === 'auth/github')
      return reply({
        configured: true,
        setup_required: false,
        session: signedIn
          ? { display_name: 'Local owner', csrf_token: 'csrf', active_project_id: active }
          : null,
      })
    if (path === 'auth/logout') {
      signedIn = false
      return reply({})
    }
    if (path === 'onboarding')
      return reply({
        organizations: [{ id: 'org-1', name: 'Studio', name_version: 0, archived_at: null }],
        projects: [
          project(alpha, 'Alpha'),
          project(beta, 'Beta'),
          project('unlinked', 'Gamma', { enabled: false, repository_id: null, repository: '' }),
        ],
      })
    if (path === 'onboarding/active-project') {
      active = JSON.parse(String(init?.body)).project_id
      return reply({})
    }
    if (path === 'session') return reply({ project_id: active })
    if (path === 'inbox')
      return reply({
        items: Object.entries(options.titles ?? {}).map(([id, title]) => ({
          id: `item-${id}`,
          source_id: 'source-1',
          revision: 'a'.repeat(64),
          needs_sync: false,
          updated_at: '2026-12-28T00:00:00Z',
          task_id: id,
          snapshot: { title, body: 'Body', key: '7', state: 'open', url: 'https://github.com/x' },
        })),
        next_cursor: '',
      })
    const history = /^workspace\/projects\/([^/]+)\/history/.exec(path)
    if (history) return reply({ tasks: options.tasks?.[history[1]] ?? [], next_cursor: '' })
    if (path.endsWith('/execution-profile'))
      return reply({ configured: false, revision: 1, profile: { target_branch: 'main' } })
    if (path.endsWith('/task-sources'))
      return reply({ connections: [], jira_configured: false, sync_enabled: false, sync: null })
    return reply({}, 404)
  })
  return calls
}
