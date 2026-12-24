import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useNavigate } from '@tanstack/react-router'
import { useState } from 'react'
import { DeleteServiceDialog } from '@/components/DeleteServiceDialog'
import { Dot, Group, Row } from '@/components/Pane'
import { Button } from '@/components/ui/Button'
import { api } from '@/lib/api'
import { who } from '@/lib/format'
import { pendingChanges } from '@/lib/pending'
import { useCanvas, useDeployChanges, useEnvironmentChanges, useLosses } from '@/lib/queries'
import { serves } from '@/lib/status'
import { useCanDeploy, useIsProjectAdmin } from '@/lib/workspace'
import { sinceThen } from '../backups/words'
import type { ServiceContext } from '../service/ServicePage'
import { backIn, endedByCopy, losesTables, lossOfCopy } from './losses'
import { Loss } from './LostTables'
import { usersOf } from './restored'

/**
 * On a database restored beside another one: that its data is still coming, then the tables the other
 * misses, on their way back into it, and who uses the other, with the way to have them use this one.
 * Their variables change, which a deployment brings to them. Once the tables are back this one has done
 * its work: using it now would lose what was written since.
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
  const watched = losesTables(node.service.database?.engine)
  const { data: losses } = useLosses(projectId, environment.id, watched)
  const navigate = useNavigate()
  const admin = useIsProjectAdmin(projectId)
  const [deleting, setDeleting] = useState(false)
  const point = useMutation({
    mutationFn: () => api.useInstead(id, environment.id),
    // The variables of several services, and the shared ones: all that is shown is read anew.
    onSuccess: () => qc.invalidateQueries(),
  })
  const deploy = useDeployChanges(projectId, environment.id)
  // What it is for is not known without them; LostTables says when they cannot be read.
  if (!canvas || !restoredFrom || (watched && !losses)) return null
  const { other, using, waiting } = usersOf(canvas, id, restoredFrom, mayWait ? changes.data?.services : undefined)
  const names = (of: typeof using) => `${who(of.map((s) => s.name))} ${of.length === 1 ? 'uses' : 'use'}`
  // Until the deployment started here is live they still use the other.
  const going = canvas.services.filter((s) => deploy.variables?.services?.includes(s.service.id) && s.state.doing).map((s) => s.service)
  const next = waiting.length > 0 ? waiting : going
  const loss = lossOfCopy(losses ?? [], id)
  const back = endedByCopy(losses ?? [], id)
  const done = !loss && back && !canvas.connections.some((c) => c.to === id)
  const still = !back && using.length > 0 && !!other
  if (!loss && !done && !still && next.length === 0) return null
  return (
    <Group>
      {loss && <Loss loss={loss} ctx={ctx} onCopy />}
      {done && (
        <Row title={backIn(back)}>
          {admin && (
            <Button size="sm" variant="destructive" onClick={() => setDeleting(true)}>
              Delete…
            </Button>
          )}
        </Row>
      )}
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
      <DeleteServiceDialog
        service={node.service}
        projectId={projectId}
        open={deleting}
        onOpenChange={setDeleting}
        onDeleted={() => void navigate({ to: '/projects/$projectId', params: { projectId }, search: (prev) => ({ env: prev.env }) })}
      />
    </Group>
  )
}
