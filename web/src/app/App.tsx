import { Link, Route, Routes } from 'react-router'
import { AppShell } from './AppShell'
import { OverviewPage } from '../pages/OverviewPage'
import { RunPage } from '../pages/RunPage'
import { DemoPage } from '../pages/DemoPage'
import { SettingsPage } from '../pages/SettingsPage'

export function App() {
  return (
    <Routes>
      <Route element={<AppShell />}>
        <Route index element={<OverviewPage />} />
        <Route path="runs/:runId" element={<RunPage />} />
        <Route path="demo" element={<DemoPage />} />
        <Route path="settings" element={<SettingsPage />} />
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
