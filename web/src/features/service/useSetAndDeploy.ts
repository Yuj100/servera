import { useChangeConfig, useDeploy } from '@/lib/queries'
import type { Deployment } from '@/lib/types'
import type { ServiceContext } from './ServicePage'
import { withValue, type SettingPath, type SettingValue } from './settings/config'

/** Changes one setting, such as the port a service listens on, and deploys that; `onlySave` leaves the deploy to the changes that wait already. */
export function useSetAndDeploy(ctx: ServiceContext, { onlySave = false, onStarted }: { onlySave?: boolean; onStarted?: (d: Deployment) => void } = {}) {
  const { id } = ctx.node.service
  const change = useChangeConfig(ctx.projectId, id, ctx.environment.id)
  const deploy = useDeploy(ctx.projectId, ctx.environment.id)
  return {
    isPending: change.isPending || deploy.isPending,
    use: <P extends SettingPath>(path: P, value: SettingValue<P>) =>
      change.mutate((c) => withValue(c, path, value), {
        onSuccess: () => {
          if (!onlySave) deploy.mutate(id, { onSuccess: onStarted })
        },
      }),
  }
}
