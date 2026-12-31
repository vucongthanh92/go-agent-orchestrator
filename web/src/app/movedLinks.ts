// Returns the new address of an old bookmark, or null when the address is current.
export function movedLink(pathname: string, search: string): string | null {
  // The GitHub callback returns to /onboarding.
  if (pathname === '/' || pathname === '/onboarding') return '/workspace'
  if (pathname === '/settings') return movedSetting(new URLSearchParams(search).get('section'))
  return movedSample(pathname, search)
}

// Project settings used to live under /settings?section=.
function movedSetting(section: string | null) {
  if (!section) return null
  const tabs: Record<string, string> = {
    repository: 'connections',
    integrations: 'connections',
    execution: 'policies',
  }
  return `/workspace?tab=${tabs[section] ?? 'overview'}`
}

// Sample screens moved under /preview. Only sample links on /tasks and /usage ever
// carried ?project=. The live screens take the project from the server session.
function movedSample(pathname: string, search: string) {
  if (pathname === '/my-tasks') return `/preview/tasks/mine${search}`
  const moved =
    pathname === '/demo' ||
    pathname.startsWith('/runs/preview-') ||
    /^\/projects\/[^/]+\/tasks\/[^/]+$/.test(pathname) ||
    (['/tasks', '/usage'].includes(pathname) && new URLSearchParams(search).has('project'))
  return moved ? `/preview${pathname}${search}` : null
}
