import { useProject } from '@/lib/queries'
import type { UUID } from '@/lib/types'
import { useWorkspace } from '@/lib/workspace'

/** Everyone but a viewer adds things: to the open project, or to the workspace in view. */
export function useMayAdd(projectId?: UUID): boolean {
  const project = useProject(projectId ?? '')
  const { current, workspaces } = useWorkspace()
  const workspace = projectId ? workspaces.find((w) => w.id === project.data?.project.workspaceId) : current
  return workspace?.role !== 'viewer'
}
