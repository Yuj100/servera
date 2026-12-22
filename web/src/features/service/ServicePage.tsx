import { useState } from 'react'
import { openPlace, servicePlaces, type ServiceTab } from '@/lib/places'
import type { CanvasService, Environment } from '@/lib/types'
import { useIsProjectAdmin } from '@/lib/workspace'
import { DatabaseTab } from '../database/DatabaseTab'
import { CodeTab } from '../functions/CodeTab'
import { BackupsTab } from './BackupsTab'
import { BucketOverview } from './BucketOverview'
import { BucketSettings } from './BucketSettings'
import { DeploymentPage } from './DeploymentPage'
import { DeploymentsTab } from './DeploymentsTab'
import { LogsTab } from './LogsTab'
import { OverviewTab } from './OverviewTab'
import { SettingsTab } from './SettingsTab'
import { TerminalTab } from './TerminalTab'
import { VariablesTab } from './VariablesTab'

export interface ServiceContext {
  projectId: string
  environment: Environment
  node: CanvasService
  allServices: CanvasService[]
  /** Call after a change that only takes effect on the next deploy. */
  markPending: () => void
  /** Opens another service (e.g. a database restored to a point in time). */
  selectService: (id: string) => void
}

/**
 * A service, up close (experience.md, "A service"): a page of its own that grew out of its card. The
 * bar above names it and leads to its places; this shows the one that is open.
 */
export function ServicePage({
  projectId,
  environment,
  node,
  allServices,
  tab,
  onTabChange,
  terminal,
  onTerminalChange,
  deploymentId,
  onDeploymentChange,
  onClose,
  onEdited,
  onSelectService,
}: {
  projectId: string
  environment: Environment
  node: CanvasService
  allServices: CanvasService[]
  tab: ServiceTab | undefined
  onTabChange: (tab: ServiceTab) => void
  /** A shell in the service, over the page. */
  terminal: boolean
  onTerminalChange: (open: boolean) => void
  deploymentId: string | undefined
  onDeploymentChange: (id: string | undefined) => void
  onClose: () => void
  /** Something was saved that only the next deploy brings (WaitingChanges). */
  onEdited: () => void
  onSelectService: (id: string) => void
}) {
  const { service, config } = node
  const isBucket = service.kind === 'bucket'
  const projectAdmin = useIsProjectAdmin(projectId)
  // A shell in a database is a superuser's, so the server opens it for project admins only. Nothing
  // floats over it: the foot of a terminal is where its prompt stands.
  const shell = terminal && !isBucket && (service.kind !== 'database' || projectAdmin)
  // What its address opens with it is there at once; what is opened later comes up over it.
  const over = deploymentId ?? (shell ? 'terminal' : undefined)
  const [arrived, setArrived] = useState(over)
  if (arrived && arrived !== over) setArrived(undefined)
  const atOnce = !!arrived
  const place = openPlace(servicePlaces(service, config.source.type === 'code'), tab)
  const ctx: ServiceContext = {
    projectId,
    environment,
    node,
    allServices,
    markPending: onEdited,
    selectService: onSelectService,
  }

  // Each place brings its own page: how wide it is and how it scrolls is its business.
  const page = () => {
    switch (place) {
      case 'code':
        return <CodeTab ctx={ctx} />
      case 'data':
        return <DatabaseTab ctx={ctx} />
      case 'logs':
        return <LogsTab ctx={ctx} />
      case 'deployments':
        return <DeploymentsTab ctx={ctx} onOpen={onDeploymentChange} />
      case 'variables':
        return <VariablesTab ctx={ctx} />
      case 'backups':
        return <BackupsTab ctx={ctx} />
      case 'settings':
        return isBucket ? <BucketSettings ctx={ctx} onDeleted={onClose} /> : <SettingsTab ctx={ctx} onDeleted={onClose} />
      default:
        return isBucket ? <BucketOverview ctx={ctx} /> : <OverviewTab ctx={ctx} onShowLogs={() => onTabChange('logs')} />
    }
  }

  return (
    <section aria-label={service.name} className="relative h-full">
      {/* What floats over the page, such as its pill, stays under what comes up over it. */}
      <div className="isolate h-full">{page()}</div>
      {shell && <TerminalTab ctx={ctx} atOnce={atOnce} onClose={() => onTerminalChange(false)} />}
      {deploymentId && !isBucket && (
        <DeploymentPage key={deploymentId} ctx={ctx} deploymentId={deploymentId} atOnce={atOnce} onOpen={onDeploymentChange} onClose={() => onDeploymentChange(undefined)} />
      )}
    </section>
  )
}
