import { useQueryClient } from '@tanstack/react-query'
import { Ban, Copy, FastForward, Undo2 } from 'lucide-react'
import { DeployIcon, RedeployIcon } from '@/components/ui/acts'
import { useState, type ReactNode } from 'react'
import { toast } from 'sonner'
import { ConfirmDialog } from '@/components/ui/ConfirmDialog'
import { MenuItem } from '@/components/ui/Menu'
import { copyText } from '@/lib/clipboard'
import { pendingChanges } from '@/lib/pending'
import { keys, useCancelDeployment, useDeploy, useRedeploy, useSetPublicVariables } from '@/lib/queries'
import { isInProgress } from '@/lib/status'
import type { Deployment } from '@/lib/types'
import { useCanDeploy } from '@/lib/workspace'
import { imageOf, isStopped, wasLive } from './deployment'
import type { ServiceContext } from './ServicePage'

/**
 * What can be done with a deployment, in one order and with one set of words, for its row and its page.
 * `dialogs` has to be rendered beside whatever shows them; `onStarted` gets the deployment a press began.
 */
export function useDeploymentActions(ctx: ServiceContext, onStarted: (d: Deployment) => void) {
  const { service, config } = ctx.node
  const envId = ctx.environment.id
  const qc = useQueryClient()
  const deploy = useDeploy(ctx.projectId, envId)
  const redeploy = useRedeploy(ctx.projectId, envId)
  const cancel = useCancelDeployment(ctx.projectId, envId)
  const setPublic = useSetPublicVariables(service.id)
  const canDeploy = useCanDeploy(ctx.projectId)
  const [asking, setAsking] = useState<Deployment | null>(null)

  // In the list at once: what a press began is on the screen before the list is read again.
  const began = (d: Deployment) => {
    qc.setQueryData<Deployment[]>(keys.deployments(service.id, envId), (l) => l && (l.some((x) => x.id === d.id) ? l : [d, ...l]))
    onStarted(d)
  }
  const back = (d: Deployment) =>
    redeploy.mutate(
      { id: d.id, rollback: true, serviceId: service.id },
      {
        onSuccess: (started) => {
          setAsking(null)
          began(started)
        },
      },
    )
  const run = {
    /** The newest commit of the branch: what a push would deploy. */
    latest: () => deploy.mutate(service.id, { onSuccess: began }),
    /** Its code, with the settings the service has now. */
    redeploy: (d: Deployment) => redeploy.mutate({ id: d.id, serviceId: service.id }, { onSuccess: began }),
    /** Its code, its settings and its variables, as they were. What was changed since goes, also what was never deployed: that is asked first. */
    putBack: (d: Deployment) => (pendingChanges(ctx.node).any ? setAsking(d) : back(d)),
    /** One that was held back, as it is and without another look (ADR 0105): nothing is built. */
    anyway: (d: Deployment) => redeploy.mutate({ id: d.id, unchecked: true, serviceId: service.id }, { onSuccess: began }),
    /** Says once and for good that everybody may read a key; what was held back for it goes live. */
    publish: (names: string[], held?: Deployment) => {
      setPublic.mutateAsync({ names, isPublic: true }).then(
        () => {
          toast(`${names.join(' and ')} ${names.length > 1 ? 'are' : 'is'} meant to be public`, { duration: 10_000, action: { label: 'Put Back', onClick: () => setPublic.mutate({ names, isPublic: false }) } })
          if (held) run.anyway(held)
        },
        () => {}, // said in a message of its own
      )
    },
    cancel: (d: Deployment) => cancel.mutate({ id: d.id, serviceId: service.id }),
  }

  const stopped = (d: Deployment) => isStopped(d, ctx.node.deployment)
  const again = (d: Deployment) => (stopped(d) ? 'Start' : 'Redeploy')
  // Where a push deploys by itself, the newest commit is the live one.
  const byHand = config.source.type === 'repo' && !config.source.autoDeploy

  /**
   * `newest` says whether it is the one to deploy the latest from: the live one, or the newest when none
   * is; `anyway`, whether it was held back and can still go live as it is. `beside` is what already
   * stands as a button next to the menu.
   */
  const items = (d: Deployment, { newest, anyway, beside }: { newest: boolean; anyway: boolean; beside?: 'redeploy' | 'putBack' | 'cancel' | 'anyway' | 'publish' }): ReactNode => {
    const busy = isInProgress(d.status)
    const past = !busy && d.status !== 'active' && d.status !== 'crashed' && wasLive(d) && !stopped(d)
    const does = busy ? 'cancel' : past ? 'putBack' : 'redeploy'
    const image = imageOf(d)
    return (
      <>
        {canDeploy && does !== beside && (
          <MenuItem icon={{ cancel: <Ban />, putBack: <Undo2 />, redeploy: <RedeployIcon /> }[does]} onSelect={() => run[does](d)}>
            {does === 'cancel' ? 'Cancel' : does === 'putBack' ? 'Put This One Back' : again(d)}
          </MenuItem>
        )}
        {canDeploy && anyway && beside !== 'anyway' && (
          <MenuItem icon={<FastForward />} onSelect={() => run.anyway(d)}>
            Deploy Anyway
          </MenuItem>
        )}
        {canDeploy && newest && !busy && byHand && (
          <MenuItem icon={<DeployIcon />} onSelect={run.latest}>
            Deploy Latest Commit
          </MenuItem>
        )}
        {(d.source.commit || image) && (
          <MenuItem icon={<Copy />} onSelect={() => void copyText(d.source.commit || image, d.source.commit ? 'Commit' : 'Image')}>
            {d.source.commit ? 'Copy Commit' : 'Copy Image'}
          </MenuItem>
        )}
      </>
    )
  }

  return {
    ...run,
    began,
    items,
    canDeploy,
    againLabel: again,
    pending: { latest: deploy.isPending, again: redeploy.isPending, cancel: cancel.isPending, publish: setPublic.isPending },
    dialogs: (
      <ConfirmDialog
        open={!!asking}
        onOpenChange={(o) => !o && setAsking(null)}
        title="Put This One Back?"
        description="Changes that are not deployed yet are lost."
        confirmLabel="Put Back"
        danger
        loading={redeploy.isPending}
        onConfirm={() => asking && back(asking)}
      />
    ),
  }
}
