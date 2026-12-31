import type { IconName } from '../components/Icon'

type Item = { to: string; label: string; icon: IconName }

export const navigation: Item[] = [
  { to: '/', label: 'Overview', icon: 'overview' },
  { to: '/inbox', label: 'Inbox', icon: 'inbox' },
  { to: '/tasks', label: 'Tasks', icon: 'tasks' },
  { to: '/runs', label: 'Runs', icon: 'pipeline' },
]
export const configuration: Item[] = [
  { to: '/providers', label: 'AI Providers', icon: 'providers' },
  { to: '/usage', label: 'Usage', icon: 'usage' },
  { to: '/settings', label: 'Settings', icon: 'settings' },
]
export const previews: Item[] = [
  { to: '/preview', label: 'Preview home', icon: 'overview' },
  { to: '/preview/tasks', label: 'Sample tasks', icon: 'tasks' },
  { to: '/preview/runs/preview-credit-01', label: 'Sample run', icon: 'pipeline' },
  { to: '/preview/usage', label: 'Sample usage', icon: 'usage' },
  { to: '/preview/demo', label: 'Interactive demo', icon: 'demo' },
]
