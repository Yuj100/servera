import { useNavigate } from '@tanstack/react-router'
import { CommandPalette } from '@/features/project/CommandPalette'
import { openingEnvironment, useCanvas, useProject } from '@/lib/queries'

/** Add (⇧⌘K) in an open project: the one list that starts everything, into the environment in view. */
export function AddDialog({ open, onOpenChange, projectId, environmentId }: { open: boolean; onOpenChange: (o: boolean) => void; projectId: string; environmentId?: string }) {
  const navigate = useNavigate()
  const project = useProject(projectId)
  const env = project.data?.environments?.find((e) => e.id === environmentId) ?? openingEnvironment(project.data?.environments ?? [])
  const canvas = useCanvas(projectId, env?.id)
  if (!env) return null
  const show = (service: string, tab?: 'overview' | 'deployments' | 'code') =>
    void navigate({ to: '/projects/$projectId', params: { projectId }, search: { env: environmentId, service, tab } })
  return (
    <CommandPalette
      open={open}
      onOpenChange={onOpenChange}
      projectId={projectId}
      environmentId={env.id}
      services={canvas.data?.services ?? []}
      onCreated={(id, kind, tab) => show(id, tab === 'code' ? 'code' : kind === 'bucket' ? 'overview' : 'deployments')}
      onSelectService={(id) => show(id)}
    />
  )
}
