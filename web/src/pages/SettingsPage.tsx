import { useSearchParams } from 'react-router'
import { PageHeader } from '../components/PageHeader'
import { Tabs } from '../components/Tabs'
import {
  AppearanceSettings,
  BackupSettings,
  GeneralSettings,
  NotificationSettings,
  RuntimeSettings,
} from '../features/settings/SettingsPanels'
import { SecuritySettings } from '../features/settings/SecuritySettings'
import ui from '../components/ui.module.css'

const tabs = [
  { id: 'general', label: 'General', content: <GeneralSettings /> },
  { id: 'notifications', label: 'Notifications', content: <NotificationSettings /> },
  { id: 'runtime', label: 'Runtime & storage', content: <RuntimeSettings /> },
  { id: 'security', label: 'Security', content: <SecuritySettings /> },
  { id: 'backup', label: 'Backup & restore', content: <BackupSettings /> },
  { id: 'appearance', label: 'Appearance', content: <AppearanceSettings /> },
]

export function SettingsPage() {
  const [params, setParams] = useSearchParams()
  const tab = params.get('tab')
  return (
    <section className={ui.page}>
      <PageHeader title="Settings">
        Settings for this installation. Project settings are in Workspace.
      </PageHeader>
      <Tabs
        label="Application settings"
        tabs={tabs}
        active={tabs.some((item) => item.id === tab) ? tab! : 'general'}
        onChange={(id) => setParams({ tab: id }, { replace: true })}
      />
    </section>
  )
}
