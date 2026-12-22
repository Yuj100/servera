import { useChangeConfig, useDeploy } from '@/lib/queries'
import type { Deployment } from '@/lib/types'
import type { ServiceContext } from './ServicePage'
import { withValue } from './settings/config'

/** Sends requests to the port a service listens on, and deploys that; `onlySave` leaves the deploy to the changes that wait already. */
export function useUsePort(ctx: ServiceContext, { onlySave = false, onStarted }: { onlySave?: boolean; onStarted?: (d: Deployment) => void } = {}) {
  const { id } = ctx.node.service
  const change = useChangeConfig(ctx.projectId, id, ctx.environment.id)
  const deploy = useDeploy(ctx.projectId, ctx.environment.id)
  return {
    isPending: change.isPending || deploy.isPending,
    use: (port: number) =>
      change.mutate((c) => withValue(c, 'networking.port', port), {
        onSuccess: () => {
          if (!onlySave) deploy.mutate(id, { onSuccess: onStarted })
        },
      }),
  }
}
