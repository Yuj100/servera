import { useQueryClient } from '@tanstack/react-query'
import { Ban, Copy, FastForward, Square, Undo2 } from 'lucide-react'
import { DeployIcon, RedeployIcon } from '@/components/ui/acts'
import { useState, type ReactNode } from 'react'
import { toast } from 'sonner'
import { ConfirmDialog } from '@/components/ui/ConfirmDialog'
import { MenuItem, MenuSeparator } from '@/components/ui/Menu'
import { copyText } from '@/lib/clipboard'
import { keys, useCancelDeployment, useDeploy, useRedeploy, useSetPublicVariables } from '@/lib/queries'
import { isInProgress } from '@/lib/status'
import type { Deployment } from '@/lib/types'
import { useCanDeploy } from '@/lib/workspace'
import { imageOf, sameSettings, wasLive, wasStopped } from './deployment'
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
  const [stopping, setStopping] = useState<Deployment | null>(null)

  // In the list at once: what a press began is on the screen before the list is read again.
  const began = (d: Deployment) => {
    qc.setQueryData<Deployment[]>(keys.deployments(service.id, envId), (l) => l && (l.some((x) => x.id === d.id) ? l : [d, ...l]))
    onStarted(d)
  }
  const run = {
    /** The newest commit of the branch, or the newest image of the tag: what a push would deploy. */
    latest: () => deploy.mutate(service.id, { onSuccess: began }),
    /** Its code, with the settings the service has now. */
    redeploy: (d: Deployment) => redeploy.mutate({ id: d.id, serviceId: service.id }, { onSuccess: began }),
    /** Its code and its settings, as they were. */
    putBack: (d: Deployment) => redeploy.mutate({ id: d.id, rollback: true, serviceId: service.id }, { onSuccess: began }),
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

  const latest = config.source.type === 'image' ? 'Deploy Latest Image' : 'Deploy Latest Commit'
  const again = (d: Deployment) => (wasStopped(d) ? 'Start' : 'Redeploy')

  /**
   * `newest` says whether it is the one to deploy the latest from: the live one, or the newest when none
   * is; `anyway`, whether it was held back and can still go live as it is. `beside` is what already
   * stands as a button next to the menu.
   */
  const items = (d: Deployment, { newest, anyway, beside }: { newest: boolean; anyway: boolean; beside?: 'redeploy' | 'putBack' | 'cancel' | 'anyway' | 'publish' }): ReactNode => {
    const busy = isInProgress(d.status)
    const live = d.status === 'active' || d.status === 'crashed'
    const past = !live && !busy && wasLive(d) && !wasStopped(d)
    const same = sameSettings(d, config)
    const image = imageOf(d)
    return (
      <>
        {canDeploy && busy && beside !== 'cancel' && (
          <MenuItem icon={<Ban />} onSelect={() => run.cancel(d)}>
            Cancel
          </MenuItem>
        )}
        {canDeploy && anyway && beside !== 'anyway' && (
          <MenuItem icon={<FastForward />} onSelect={() => run.anyway(d)}>
            Deploy Anyway
          </MenuItem>
        )}
        {canDeploy && past && beside !== 'putBack' && (
          <MenuItem icon={<Undo2 />} hint={same ? undefined : 'With the settings it had'} onSelect={() => run.putBack(d)}>
            Put This One Back
          </MenuItem>
        )}
        {canDeploy && !busy && !(past && same) && beside !== 'redeploy' && (
          <MenuItem icon={<RedeployIcon />} hint={same ? undefined : 'With the settings of today'} onSelect={() => run.redeploy(d)}>
            {again(d)}
          </MenuItem>
        )}
        {canDeploy && !busy && !past && !same && (
          <MenuItem icon={<Undo2 />} hint="With the settings it had" onSelect={() => run.putBack(d)}>
            {again(d)} as It Was
          </MenuItem>
        )}
        {canDeploy && newest && !busy && config.source.type && config.source.type !== 'code' && (
          <MenuItem icon={<DeployIcon />} onSelect={run.latest}>
            {latest}
          </MenuItem>
        )}
        {(d.source.commit || image) && (
          <MenuItem icon={<Copy />} onSelect={() => void copyText(d.source.commit || image, d.source.commit ? 'Commit' : 'Image')}>
            {d.source.commit ? 'Copy Commit' : 'Copy Image'}
          </MenuItem>
        )}
        {canDeploy && live && (
          <>
            <MenuSeparator />
            <MenuItem icon={<Square />} onSelect={() => setStopping(d)}>
              Stop…
            </MenuItem>
          </>
        )}
      </>
    )
  }

  return {
    ...run,
    items,
    canDeploy,
    latestLabel: latest,
    againLabel: again,
    pending: { latest: deploy.isPending, again: redeploy.isPending, cancel: cancel.isPending, publish: setPublic.isPending },
    dialogs: (
      <ConfirmDialog
        open={!!stopping}
        onOpenChange={(o) => !o && setStopping(null)}
        title={`Stop ${service.name}?`}
        description={service.kind === 'database' ? 'Apps that use it lose their connection until it is started again. Its data stays.' : 'It goes offline until it is started again.'}
        confirmLabel="Stop"
        danger
        loading={cancel.isPending}
        onConfirm={() => stopping && cancel.mutate({ id: stopping.id, serviceId: service.id }, { onSuccess: () => setStopping(null) })}
      />
    ),
  }
}
