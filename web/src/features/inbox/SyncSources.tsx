import { useState } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import { mutation, workspaceRequest } from '../onboarding/api'
import { useSourceStatus } from '../session/projectQueries'
import { useOwnerWorkspace } from '../session/useOwnerWorkspace'
import ui from '../../components/ui.module.css'

// Asks the server to import tickets. It never creates a task or starts an agent.
// Only the owner session may sync, so a paired browser does not see this button.
export function SyncSources({ project }: { project: string }) {
  const client = useQueryClient()
  const { session } = useOwnerWorkspace()
  const { data } = useSourceStatus(session ? project : undefined)
  const [busy, setBusy] = useState(false)
  const [result, setResult] = useState('')
  if (!session) return null
  const connections = data?.connections ?? []

  async function sync(csrf: string) {
    setBusy(true)
    setResult('')
    try {
      for (const { provider } of connections) {
        await workspaceRequest(
          `workspace/projects/${project}/task-sources/${provider}/sync`,
          mutation(csrf, { run: true }),
        )
      }
      setResult('Sync queued. Refresh the Inbox when it completes.')
    } catch {
      setResult('Sync request not confirmed. Check the source status before trying again.')
    } finally {
      void client.invalidateQueries({ queryKey: ['project', project, 'task-sources'] })
      setBusy(false)
    }
  }

  return (
    <>
      <button
        className={ui.primary}
        disabled={busy || !data?.sync_enabled || connections.length === 0}
        onClick={() => void sync(session.csrf_token)}
      >
        {busy ? 'Requesting sync…' : 'Sync sources'}
      </button>
      {result && (
        <span role="status" className={ui.small}>
          {result}
        </span>
      )}
    </>
  )
}
