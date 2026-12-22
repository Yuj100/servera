import { Backups } from '../backups/Backups'
import { useRuns } from '../backups/useProtection'
import type { ServiceContext } from './ServicePage'

/** A database's Backups; an app's are its volume's (features/volume). */
export function BackupsTab({ ctx }: { ctx: ServiceContext }) {
  const { service, config } = ctx.node
  const runs = useRuns(ctx.node)
  return (
    <Backups
      subject={{ projectId: ctx.projectId, envId: ctx.environment.id, service, config, name: service.name, isVolume: false, ...runs, markPending: ctx.markPending }}
    />
  )
}
