import { useQuery } from '@tanstack/react-query'
import { getPreviewRun } from './preview'

export function usePreviewRun(id: string) {
  return useQuery({ queryKey: ['preview', 'runs', id], queryFn: () => getPreviewRun(id) })
}
