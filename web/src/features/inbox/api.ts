import { limited } from '../../lib/limit'

export type LocalSession = {
  project_id: string
  user_id: string
  display_name: string
  organization: string
  repository: string
  csrf_token: string
  expires_at: string
}
export type Source = {
  id: string
  provider: string
  origin: string
  container_id: string
  enabled: boolean
  deliveries: number
  last_received: string | null
  receiver_url: string
}
export type InboxItem = {
  id: string
  source_id: string
  external_id: string
  revision: string
  needs_sync: boolean
  updated_at: string
  task_id?: string
  run_id?: string
  task_state?: string
  accepted_revision?: string
  snapshot: { title: string; body: string; key: string; state: string; url: string }
}
export type Receipt = { task_id: string; run_id: string; state: string }
export class InboxError extends Error {
  status: number
  constructor(status: number) {
    super(
      status === 409
        ? 'Source or request changed. Refresh the Inbox before continuing.'
        : 'Local Inbox request failed.',
    )
    this.status = status
  }
}
export async function inboxRequest<T>(path: string, init: RequestInit = {}): Promise<T> {
  const response = await limited(() =>
    fetch(`/v1/ui/${path}`, {
      ...init,
      credentials: 'same-origin',
      cache: 'no-store',
      signal: AbortSignal.timeout(8000),
    }),
  )
  if (!response.ok) throw new InboxError(response.status)
  return response.json() as Promise<T>
}
export function forwardCommand(source: Source, repository: string) {
  const match = /^https:\/\/github\.com\/([\w.-]+\/[\w.-]+)$/.exec(repository)
  if (
    source.provider !== 'github' ||
    !match ||
    !/^http:\/\/(127\.0\.0\.1|localhost):\d+\/webhooks\/github\/[a-f0-9-]+$/.test(
      source.receiver_url,
    )
  )
    return null
  return `gh webhook forward --repo=${match[1]} --events=issues --url=${source.receiver_url} --secret='<dedicated-development-secret>'`
}

export function providerName(provider: string | undefined) {
  return provider === 'github' ? 'GitHub Issues' : provider === 'jira' ? 'Jira Cloud' : 'Unknown'
}

export type TicketStatus = 'new' | 'sync' | 'created'
export function ticketStatus(item: InboxItem): TicketStatus {
  if (item.task_id) return 'created'
  return item.needs_sync ? 'sync' : 'new'
}
