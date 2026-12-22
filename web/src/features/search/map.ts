import { useMutation, useQueryClient } from '@tanstack/react-query'
import { toast } from 'sonner'
import { api } from '@/lib/api'
import { keys } from '@/lib/queries'
import type { UUID } from '@/lib/types'

/** The map's own button, for those who do not see it. */
export const showEverything = () => document.querySelector<HTMLElement>('button[aria-label="Show Everything"]')

/** Lays the map out again, as its own menu does, with Undo. */
export function useArrange(projectId: UUID, environmentId: UUID) {
  const qc = useQueryClient()
  const settle = async () => {
    const map = document.querySelector('.react-flow')
    map?.classList.add('canvas-gliding')
    setTimeout(() => map?.classList.remove('canvas-gliding'), 600)
    await qc.invalidateQueries({ queryKey: keys.projectCanvases(projectId) })
    requestAnimationFrame(() => showEverything()?.click())
  }
  return useMutation({
    mutationFn: () => api.arrangeCanvas(projectId, environmentId),
    onSuccess: async ({ before }) => {
      await settle()
      toast.success('Arranged', {
        action: {
          label: 'Undo',
          onClick: () => void Promise.all(Object.entries(before).map(([id, p]) => api.updateService(id, { canvasX: p.x, canvasY: p.y }))).then(settle),
        },
      })
    },
  })
}
