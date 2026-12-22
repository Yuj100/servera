import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useNavigate } from '@tanstack/react-router'
import { toast } from 'sonner'
import { Group, Row } from '@/components/Pane'
import { Button } from '@/components/ui/Button'
import { api } from '@/lib/api'
import { who } from '@/lib/format'
import { useCanvas } from '@/lib/queries'
import { useCanDeploy } from '@/lib/workspace'
import type { ServiceContext } from '../service/ServicePage'

/**
 * On a database restored beside another one: who still uses the other, and the way to have them use
 * this one. Their variables change, and wait for a deployment as any change does.
 */
export function RestoredFrom({ ctx }: { ctx: ServiceContext }) {
  const { projectId, environment, node } = ctx
  const { id, restoredFrom } = node.service
  const canvas = useCanvas(projectId, environment.id)
  const canDeploy = useCanDeploy(projectId)
  const qc = useQueryClient()
  const navigate = useNavigate()
  const { services = [], connections = [] } = canvas.data ?? {}
  const from = services.find((s) => s.service.id === restoredFrom)?.service
  const users = services.filter(({ service: s }) => !s.standbyOf && !s.restoredFrom && connections.some((c) => c.from === s.id && c.to === restoredFrom))
  const names = who(users.map((s) => s.service.name))
  const one = users.length === 1
  const point = useMutation({
    mutationFn: () => api.useInstead(id, environment.id),
    onSuccess: async () => {
      // The variables of several services, and the shared ones: all that is shown is read anew.
      await qc.invalidateQueries()
      const show = () => void navigate({ to: '/projects/$projectId', params: { projectId }, search: { env: environment.id } })
      toast.success(`${names} ${one ? 'uses' : 'use'} this database from the next deployment`, { action: { label: 'Show Changes', onClick: show } })
    },
  })
  if (!from || users.length === 0) return null
  return (
    <Group>
      <Row title={`${names} ${one ? 'uses' : 'use'} ${from.name}`}>
        {canDeploy && (
          <Button size="sm" loading={point.isPending} onClick={() => point.mutate()}>
            Use This One
          </Button>
        )}
      </Row>
    </Group>
  )
}
