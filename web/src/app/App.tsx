import { Link, Navigate, Route, Routes, useLocation } from 'react-router'
import ui from '../components/ui.module.css'
import { AppShell } from './AppShell'
import { legacyPreviewPath } from './legacyPreview'
import { InboxPage } from '../pages/InboxPage'
import { LoginPage } from '../pages/LoginPage'
import { OverviewPage } from '../pages/OverviewPage'
import { ProvidersPage } from '../pages/ProvidersPage'
import { RunPage } from '../pages/RunPage'
import { RunsPage } from '../pages/RunsPage'
import { TaskPage } from '../pages/TaskPage'
import { TasksPage } from '../pages/TasksPage'
import { UsagePage } from '../pages/UsagePage'
import { WorkspaceManagementPage } from '../pages/WorkspaceManagementPage'
import { DemoPage } from '../pages/preview/DemoPage'
import { PreviewPage } from '../pages/preview/PreviewPage'
import { SampleRunPage } from '../pages/preview/SampleRunPage'
import { SampleTaskPage } from '../pages/preview/SampleTaskPage'
import { SampleTasksPage } from '../pages/preview/SampleTasksPage'
import { SampleUsagePage } from '../pages/preview/SampleUsagePage'

export function App() {
  const { pathname, search } = useLocation()
  // Redirect before the shell mounts, so an old sample link never calls the API.
  const moved = legacyPreviewPath(pathname, search)
  if (moved) return <Navigate to={moved} replace />
  return (
    <Routes>
      <Route element={<AppShell />}>
        <Route index element={<OverviewPage />} />
        <Route path="inbox" element={<InboxPage />} />
        <Route path="tasks" element={<TasksPage />} />
        <Route path="tasks/:taskId" element={<TaskPage />} />
        <Route path="runs" element={<RunsPage />} />
        <Route path="runs/:runId" element={<RunPage />} />
        <Route path="providers" element={<ProvidersPage />} />
        <Route path="usage" element={<UsagePage />} />
        <Route path="settings" element={<WorkspaceManagementPage />} />
        <Route path="login" element={<LoginPage />} />
        {/* The GitHub callback returns to /onboarding. */}
        <Route path="onboarding" element={<Navigate to="/settings" replace />} />

        <Route path="preview" element={<PreviewPage />} />
        <Route path="preview/tasks" element={<SampleTasksPage />} />
        <Route path="preview/tasks/mine" element={<SampleTasksPage mine />} />
        <Route path="preview/projects/:projectId/tasks/:taskId" element={<SampleTaskPage />} />
        <Route path="preview/runs/:runId" element={<SampleRunPage />} />
        <Route path="preview/usage" element={<SampleUsagePage />} />
        <Route path="preview/demo" element={<DemoPage />} />

        <Route
          path="*"
          element={
            <section className={ui.page}>
              <h1>Page not found</h1>
              <p>This route is not part of the web app.</p>
              <Link to="/">Return to Overview</Link>
            </section>
          }
        />
      </Route>
    </Routes>
  )
}
