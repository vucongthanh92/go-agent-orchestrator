import type { IconName } from '../components/Icon'

type Item = { to: string; label: string; icon: IconName }

export const sections: { title: string; items: Item[] }[] = [
  {
    title: 'Work',
    items: [
      { to: '/workspace', label: 'Workspace', icon: 'workspace' },
      { to: '/inbox', label: 'Inbox', icon: 'inbox' },
      { to: '/tasks', label: 'Tasks', icon: 'tasks' },
      { to: '/runs', label: 'Runs', icon: 'pipeline' },
    ],
  },
  {
    title: 'Control',
    items: [
      { to: '/providers', label: 'AI Providers', icon: 'providers' },
      { to: '/usage', label: 'Usage', icon: 'usage' },
      { to: '/settings', label: 'Settings', icon: 'settings' },
    ],
  },
]

export const previews = [
  { to: '/preview', label: 'Preview home' },
  { to: '/preview/tasks', label: 'Sample tasks' },
  { to: '/preview/review', label: 'Task review' },
  { to: '/preview/runs/preview-credit-01', label: 'Sample run' },
  { to: '/preview/usage', label: 'Sample usage' },
  { to: '/preview/demo', label: 'Interactive demo' },
]
