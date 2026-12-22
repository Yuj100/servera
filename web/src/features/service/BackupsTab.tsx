import { Backups } from '../backups/Backups'
import type { ServiceContext } from './ServicePage'

/** A database's Backups; an app's are its volume's (features/volume). */
export function BackupsTab({ ctx }: { ctx: ServiceContext }) {
  const { service, config, deployment } = ctx.node
  return (
    <Backups
      subject={{ projectId: ctx.projectId, envId: ctx.environment.id, service, config, name: service.name, isVolume: false, running: deployment?.status === 'active', markPending: ctx.markPending }}
    />
  )
}
