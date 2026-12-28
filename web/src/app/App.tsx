import { Link, Navigate, Route, Routes } from 'react-router'
import { AppShell } from './AppShell'
import { OverviewPage } from '../pages/OverviewPage'
import { RunPage } from '../pages/RunPage'
import { UsagePage } from '../pages/UsagePage'
import { TasksPage } from '../pages/TasksPage'
import { TaskDetailPage } from '../pages/TaskDetailPage'
import { DemoPage } from '../pages/DemoPage'
import { SettingsPage } from '../pages/SettingsPage'
import { LoginPage } from '../pages/LoginPage'
import { WorkspaceManagementPage } from '../pages/WorkspaceManagementPage'
import { InboxPage } from '../pages/InboxPage'

export function App() {
  return (
    <Routes>
      <Route element={<AppShell />}>
        <Route index element={<WorkspaceManagementPage />} />
        <Route path="preview" element={<OverviewPage />} />
        <Route path="runs/:runId" element={<RunPage />} />
        <Route path="usage" element={<UsagePage />} />
        <Route path="my-tasks" element={<TasksPage mine />} />
        <Route path="tasks" element={<TasksPage />} />
        <Route path="projects/:projectId/tasks/:taskId" element={<TaskDetailPage />} />
        <Route path="demo" element={<DemoPage />} />
        <Route path="settings" element={<SettingsPage />} />
        <Route path="inbox" element={<InboxPage />} />
        <Route path="login" element={<LoginPage />} />
        <Route path="onboarding" element={<Navigate to="/" replace />} />
        <Route
          path="*"
          element={
            <section>
              <h1>Page not found</h1>
              <p>This route is not part of the web foundation.</p>
              <Link to="/">Return to workspace</Link>
            </section>
          }
        />
      </Route>
    </Routes>
  )
}
