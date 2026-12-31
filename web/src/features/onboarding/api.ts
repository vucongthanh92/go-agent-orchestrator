import { limited } from '../../lib/limit'

export type OwnerSession = {
  user_id: string
  display_name: string
  csrf_token: string
  active_project_id: string | null
  expires_at: string
}
export type LoginStatus = {
  configured: boolean
  setup_required: boolean
  session: OwnerSession | null
}
export type Organization = {
  id: string
  name: string
  name_version: number
  archived_at: string | null
  lifecycle_version: number
}
export type Project = {
  id: string
  org_id: string
  name: string
  name_version: number
  archived_at: string | null
  lifecycle_version: number
  repository: string
  enabled: boolean
  repository_id: number | null
  publish_grant_configured?: boolean
}
export type Workspace = {
  organizations: Organization[]
  projects: Project[]
  publish_app_configured?: boolean
}
export type Repository = { id: number; full_name: string; html_url: string; default_branch: string }
export class WorkspaceError extends Error {
  status: number
  detail: string
  constructor(status: number, detail = '') {
    super(
      status === 401
        ? 'Sign in again to continue.'
        : status === 403
          ? 'Access or setup was rejected. Check your local setup code and permissions.'
          : status === 409
            ? 'This request or repository is already linked. Refresh the workspace to reconcile.'
            : status === 400
              ? 'Check the name and public repository selection.'
              : 'Workspace request could not be confirmed. Refresh before creating another resource.',
    )
    this.status = status
    this.detail = detail
  }
}
export async function workspaceRequest<T>(path: string, init: RequestInit = {}): Promise<T> {
  const response = await limited(() =>
    fetch(`/v1/ui/${path}`, {
      ...init,
      credentials: 'same-origin',
      cache: 'no-store',
      signal: AbortSignal.timeout(15000),
    }),
  )
  if (!response.ok) {
    const body = (await response.json().catch(() => null)) as { error?: unknown } | null
    throw new WorkspaceError(response.status, typeof body?.error === 'string' ? body.error : '')
  }
  return response.json() as Promise<T>
}
export function mutation(csrf: string, body: unknown, key?: string): RequestInit {
  return {
    method: 'POST',
    headers: {
      'Content-Type': 'application/json',
      'X-CSRF-Token': csrf,
      ...(key ? { 'Idempotency-Key': key } : {}),
    },
    body: JSON.stringify(body),
  }
}
