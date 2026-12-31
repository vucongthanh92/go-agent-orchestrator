import { Link, useParams } from 'react-router'
import { EmptyState, Skeleton } from '../../components/States'
import { previewRuns } from '../../features/runs/preview'
import { RunDetail } from '../../features/runs/RunDetail'
import { usePreviewRun } from '../../features/runs/usePreviewRun'
import ui from '../../components/ui.module.css'

export function SampleRunPage() {
  const { runId = '' } = useParams()
  const query = usePreviewRun(runId)
  return (
    <section className={ui.page}>
      {query.isPending ? (
        <Skeleton label="Loading preview…" />
      ) : query.isError ? (
        <EmptyState title="Preview run not found">
          <p>The preview contains two synthetic fixtures, not a live run directory.</p>
          <Link to="/preview">Return to the preview</Link>
        </EmptyState>
      ) : (
        <RunDetail
          key={runId}
          run={query.data}
          breadcrumb={
            <>
              Synthetic fixtures:{' '}
              {previewRuns.map((run, index) => (
                <span key={run.id}>
                  {index > 0 && ' · '}
                  <Link
                    to={`/preview/runs/${run.id}`}
                    aria-current={run.id === runId ? 'page' : undefined}
                  >
                    {run.label}
                  </Link>
                </span>
              ))}
            </>
          }
        />
      )}
    </section>
  )
}
