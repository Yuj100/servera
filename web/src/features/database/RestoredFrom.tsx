import { useMutation, useQueryClient } from '@tanstack/react-query'
import { Dot, Group, Row } from '@/components/Pane'
import { Button } from '@/components/ui/Button'
import { api } from '@/lib/api'
import { who } from '@/lib/format'
import { pendingChanges } from '@/lib/pending'
import { useCanvas, useDeployChanges, useEnvironmentChanges, useLosses } from '@/lib/queries'
import { serves } from '@/lib/status'
import { useCanDeploy } from '@/lib/workspace'
import { sinceThen } from '../backups/words'
import type { ServiceContext } from '../service/ServicePage'
import { lossOfCopy } from './losses'
import { Loss } from './LostTables'
import { usersOf } from './restored'
import { useLossNews } from './useLossNews'

/**
 * On a database restored beside another one: that its data is still coming, then the tables the other
 * misses, on their way back into it, and who uses the other, with the way to have them use this one.
 * Their variables change, which a deployment brings to them.
 */
export function RestoredFrom({ ctx }: { ctx: ServiceContext }) {
  const { restoringTo } = ctx.node.service
  if (restoringTo) {
    return (
      <Group>
        <Row lead={<Dot tone="warning" />} title="Its data is still being restored" value={`to ${sinceThen(restoringTo)}`} />
      </Group>
    )
  }
  return serves(ctx.node.state) ? <Users ctx={ctx} /> : null
}

function Users({ ctx }: { ctx: ServiceContext }) {
  const { projectId, environment, node } = ctx
  const { id, restoredFrom } = node.service
  const { data: canvas } = useCanvas(projectId, environment.id)
  const canDeploy = useCanDeploy(projectId)
  const qc = useQueryClient()
  // Whether they were pointed here is among the changes that wait, by the names of the variables.
  const mayWait = !!canvas?.services.some((s) => pendingChanges(s).variables && canvas.connections.some((c) => c.from === s.service.id && c.to === id))
  const changes = useEnvironmentChanges(projectId, environment.id, mayWait)
  const losses = useLosses(projectId, environment.id, node.service.database?.engine === 'postgres').data
  useLossNews(ctx, losses)
  const point = useMutation({
    mutationFn: () => api.useInstead(id, environment.id),
    // The variables of several services, and the shared ones: all that is shown is read anew.
    onSuccess: () => qc.invalidateQueries(),
  })
  const deploy = useDeployChanges(projectId, environment.id)
  if (!canvas || !restoredFrom) return null
  const { other, using, waiting } = usersOf(canvas, id, restoredFrom, mayWait ? changes.data?.services : undefined)
  const names = (of: typeof using) => `${who(of.map((s) => s.name))} ${of.length === 1 ? 'uses' : 'use'}`
  // Until the deployment started here is live they still use the other.
  const going = canvas.services.filter((s) => deploy.variables?.services?.includes(s.service.id) && s.state.doing).map((s) => s.service)
  const next = waiting.length > 0 ? waiting : going
  const loss = lossOfCopy(losses ?? [], id)
  const still = using.length > 0 && !!other
  if (!loss && !still && next.length === 0) return null
  return (
    <Group>
      {loss && <Loss loss={loss} ctx={ctx} onCopy />}
      {still ? (
        <Row title={`${names(using)} ${other.name}`}>
          {canDeploy && (
            <Button size="sm" loading={point.isPending} onClick={() => point.mutate()}>
              Use This One
            </Button>
          )}
        </Row>
      ) : (
        next.length > 0 && (
          <Row lead={<Dot tone="change" />} title={`${names(next)} this one from ${next.length === 1 ? 'its' : 'their'} next deployment`}>
            {canDeploy && (
              <Button size="sm" loading={deploy.isPending || waiting.length === 0} onClick={() => deploy.mutate({ services: waiting.map((s) => s.id) })}>
                Deploy
              </Button>
            )}
          </Row>
        )
      )}
    </Group>
  )
}
