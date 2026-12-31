// Sample screens moved under /preview. Returns the new address of an old bookmark.
// Only sample links on /tasks and /usage ever carried ?project=. The live screens take
// the project from the server session, never from the URL.
export function legacyPreviewPath(pathname: string, search: string): string | null {
  if (pathname === '/my-tasks') return `/preview/tasks/mine${search}`
  const moved =
    pathname === '/demo' ||
    pathname.startsWith('/runs/preview-') ||
    /^\/projects\/[^/]+\/tasks\/[^/]+$/.test(pathname) ||
    (['/tasks', '/usage'].includes(pathname) && new URLSearchParams(search).has('project'))
  return moved ? `/preview${pathname}${search}` : null
}
