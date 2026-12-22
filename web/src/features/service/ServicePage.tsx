import { useState } from 'react'
import { toast } from 'sonner'
import { Closer } from '@/components/Closer'
import { openPlace, servicePlaces, type ServiceTab } from '@/lib/places'
import { pendingChanges } from '@/lib/pending'
import { useDeployChanges } from '@/lib/queries'
import type { CanvasService, Environment } from '@/lib/types'
import { useIsProjectAdmin } from '@/lib/workspace'
import { DatabaseTab } from '../database/DatabaseTab'
import { CodeTab } from '../functions/CodeTab'
import { BackupsTab } from './BackupsTab'
import { BucketOverview } from './BucketOverview'
import { BucketTab } from './BucketTab'
import { ChangesBar } from './ChangesBar'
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
  onSelectService: (id: string) => void
}) {
  const { service, config } = node
  const isBucket = service.kind === 'bucket'
  const [edited, setEdited] = useState(false)
  // A deploy started anywhere (the canvas's bar, the command palette, a push) takes what was edited
  // here: the edit no longer waits, so the banner goes with it.
  const latestDeployment = node.next?.id ?? node.deployment?.id // the one on its way, else the one running
  const [deployedFrom, setDeployedFrom] = useState(latestDeployment)
  if (latestDeployment !== deployedFrom) {
    setDeployedFrom(latestDeployment)
    setEdited(false)
  }
  const changes = pendingChanges(node)
  const pending = edited || changes.any
  const deploy = useDeployChanges(projectId, environment.id)
  const projectAdmin = useIsProjectAdmin(projectId)
  const place = openPlace(servicePlaces(service, config.source.type === 'code'), tab)
  const ctx: ServiceContext = {
    projectId,
    environment,
    node,
    allServices,
    markPending: () => setEdited(true),
    selectService: onSelectService,
  }

  const afterDeploy = () => {
    setEdited(false)
    if (!isBucket) onTabChange('deployments')
  }
  // Deploys what this service changed as a change set of its own (ADR 0056).
  const runDeploy = () =>
    deploy.mutate(
      { services: [service.id] },
      {
        onSuccess: (res) => {
          if (res.failed.length > 0) {
            toast.error(res.failed[0].error)
            return
          }
          toast.success(`Deploying ${service.name}`)
          afterDeploy()
        },
      },
    )

  // Each place brings its own page: how wide it is and how it scrolls is its business.
  const page = () => {
    switch (place) {
      case 'files':
        return <BucketTab ctx={ctx} />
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
        return <SettingsTab ctx={ctx} onDeleted={onClose} />
      default:
        return isBucket ? <BucketOverview ctx={ctx} /> : <OverviewTab ctx={ctx} onShowLogs={() => onTabChange('logs')} />
    }
  }

  return (
    <section aria-label={service.name} className="relative h-full">
      {page()}
      {pending && (
        <ChangesBar
          projectId={projectId}
          environmentId={environment.id}
          serviceId={service.id}
          serviceName={service.name}
          pending={changes}
          deploying={deploy.isPending}
          onDeploy={runDeploy}
          onDeployed={afterDeploy}
          onDiscarded={() => setEdited(false)}
        />
      )}
      {/* A shell in a database is a superuser's, so the server opens it for project admins only. */}
      {terminal && !isBucket && (service.kind !== 'database' || projectAdmin) && (
        <Closer title="Terminal" onClose={() => onTerminalChange(false)}>
          <TerminalTab ctx={ctx} />
        </Closer>
      )}
      {deploymentId && !isBucket && (
        <DeploymentPage key={deploymentId} ctx={ctx} deploymentId={deploymentId} onOpen={onDeploymentChange} onClose={() => onDeploymentChange(undefined)} />
      )}
    </section>
  )
}
