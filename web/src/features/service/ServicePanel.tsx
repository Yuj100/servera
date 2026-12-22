import { ExternalLink, X } from 'lucide-react'
import { useEffect, useState } from 'react'
import { toast } from 'sonner'
import type { ServiceTab } from '@/lib/places'
import { ServiceIcon } from '@/components/ServiceIcon'
import { TabsContent, TabsRoot, UnderlineTabs, underlineTab } from '@/components/ui/Tabs'
import { cn } from '@/lib/cn'
import { isTypingTarget } from '@/lib/platform'
import { pendingChanges } from '@/lib/pending'
import { useDeployChanges } from '@/lib/queries'
import { serviceKindLabel } from '@/lib/serviceKind'
import type { CanvasService, Environment } from '@/lib/types'
import { useIsProjectAdmin } from '@/lib/workspace'
import { domainHref, openHost, primaryDomain } from '@/lib/domainState'
import { DatabaseTab } from '../database/DatabaseTab'
import { CodeTab } from '../functions/CodeTab'
import { BackupsTab } from './BackupsTab'
import { BucketTab } from './BucketTab'
import { ChangesBar } from './ChangesBar'
import { DeploymentSheet, DeploymentsTab } from './DeploymentsTab'
import { LogsTab } from './LogsTab'
import { OverviewTab } from './OverviewTab'
import { SettingsTab } from './SettingsTab'
import { TerminalTab } from './TerminalTab'
import { VariablesTab } from './VariablesTab'

export interface ServicePanelContext {
  projectId: string
  environment: Environment
  node: CanvasService
  allServices: CanvasService[]
  /** Call after a change that only takes effect on the next deploy. */
  markPending: () => void
  /** Opens another service's panel (e.g. a database restored to a point in time). */
  selectService: (id: string) => void
}

/** The parts a service has, in order: the first one always answers "is it OK?". */
function tabsFor(kind: string, standby: boolean, isFunction: boolean): Array<{ id: ServiceTab; label: string }> {
  if (kind === 'bucket') {
    return [
      { id: 'overview', label: 'Overview' },
      { id: 'settings', label: 'Settings' },
    ]
  }
  if (kind === 'database') {
    return [
      { id: 'overview', label: 'Overview' },
      { id: 'data', label: 'Data' },
      // A standby's backups are its database's (ADR 0032).
      ...(standby ? [] : [{ id: 'backups' as const, label: 'Backups' }]),
      { id: 'logs', label: 'Logs' },
      { id: 'settings', label: 'Settings' },
    ]
  }
  return [
    { id: 'overview', label: 'Overview' },
    // A function's files (ADR 0067), next to whether it runs.
    ...(isFunction ? [{ id: 'code' as const, label: 'Code' }] : []),
    { id: 'deployments', label: 'Deployments' },
    { id: 'logs', label: 'Logs' },
    { id: 'variables', label: 'Variables' },
    { id: 'settings', label: 'Settings' },
  ]
}

/**
 * The panel (experience.md, "The panel"): the chosen service, over the canvas's right side so that
 * what is around it stays in view. One row of tabs; their numbers on the keyboard too.
 */
export function ServicePanel({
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
  tab: ServiceTab
  onTabChange: (tab: ServiceTab) => void
  /** A shell in the service, over the panel. */
  terminal: boolean
  onTerminalChange: (open: boolean) => void
  deploymentId: string | undefined
  onDeploymentChange: (id: string | undefined) => void
  onClose: () => void
  onSelectService: (id: string) => void
}) {
  const { service, config, domains } = node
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
  const tabs = tabsFor(service.kind, !!service.standbyOf, config.source.type === 'code')
  const activeTab = tabs.some((t) => t.id === tab) ? tab : tabs[0].id
  const ctx: ServicePanelContext = {
    projectId,
    environment,
    node,
    allServices,
    markPending: () => setEdited(true),
    selectService: onSelectService,
  }

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.metaKey || e.ctrlKey || e.altKey || isTypingTarget(e.target)) return
      if (document.querySelector('[role="dialog"]')) return
      const n = Number(e.key)
      if (n >= 1 && n <= tabs.length) {
        e.preventDefault()
        onTabChange(tabs[n - 1].id)
      }
    }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  })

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

  const domain = primaryDomain(domains)

  return (
    <aside
      aria-label={`${service.name} inspector`}
      data-inspector
      className={cn(
        // A phone gives the inspector the whole screen, an unfolded phone or a small tablet all of it
        // but a margin; from a laptop up it is a sheet beside the canvas (ADR 0049).
        'absolute inset-0 z-40 flex flex-col overflow-hidden bg-surface animate-slide-in transition-[width] duration-panel sm:inset-3 sm:rounded-panel sm:shadow-sheet lg:left-auto',
        // Data needs room: the Database tab widens the sheet; the canvas stays in view on the left.
        activeTab === 'data' || activeTab === 'code' ? 'lg:w-[clamp(640px,74vw,1320px)]' : 'lg:w-[clamp(560px,58vw,1040px)]',
      )}
    >
      <header className="flex items-center gap-3 px-4 pt-4 pb-3 sm:gap-3.5 sm:px-7 sm:pt-6 sm:pb-4">
        <ServiceIcon service={service} source={config.source} size="lg" />
        <div className="min-w-0 flex-1">
          <h2 className="truncate text-heading leading-tight font-bold tracking-tight">{service.name}</h2>
          <div className="mt-0.5 flex min-w-0 items-center gap-1.5 text-body text-fg-muted">
            <span className="shrink-0">{serviceKindLabel(service, config.source)}</span>
            {domain && (
              <>
                <span aria-hidden>·</span>
                <a
                  href={domainHref(domain)}
                  target="_blank"
                  rel="noreferrer noopener"
                  className="inline-flex min-w-0 items-center gap-1 text-fg hover:underline"
                >
                  <span className="truncate">{openHost(domain)}</span>
                  <ExternalLink className="size-3 shrink-0 text-fg-muted" />
                </a>
              </>
            )}
          </div>
        </div>
        <PanelClose label="Close (Esc)" onClick={onClose} />
      </header>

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

      <TabsRoot
        value={activeTab}
        onValueChange={(v) => onTabChange(v as ServiceTab)}
        className="flex min-h-0 flex-1 flex-col"
      >
        <div className="border-b border-border px-4 sm:px-7">
          <UnderlineTabs label={`Parts of ${service.name}`} className="-mb-px">
            {tabs.map((t, i) => (
              <button
                key={t.id}
                type="button"
                aria-current={t.id === activeTab ? 'page' : undefined}
                title={`${t.label} (${i + 1})`}
                onClick={() => onTabChange(t.id)}
                className={underlineTab}
              >
                {t.label}
              </button>
            ))}
          </UnderlineTabs>
        </div>
        <div className="relative min-h-0 flex-1 overflow-hidden">
          <TabsContent value="overview" className="h-full overflow-y-auto focus:outline-none">
            {isBucket ? (
              <BucketTab ctx={ctx} />
            ) : (
              <OverviewTab ctx={ctx} onShowLogs={() => onTabChange('logs')} onShowDeployments={() => onTabChange('deployments')} onOpenDeployment={onDeploymentChange} />
            )}
          </TabsContent>
          {!isBucket && (
            <>
              <TabsContent value="code" className="h-full focus:outline-none">
                <CodeTab ctx={ctx} />
              </TabsContent>
              <TabsContent value="deployments" className="h-full overflow-y-auto focus:outline-none">
                <DeploymentsTab ctx={ctx} onOpen={onDeploymentChange} />
              </TabsContent>
              <TabsContent value="logs" className="h-full focus:outline-none">
                <LogsTab ctx={ctx} />
              </TabsContent>
              <TabsContent value="variables" className="h-full overflow-y-auto focus:outline-none">
                <VariablesTab ctx={ctx} />
              </TabsContent>
            </>
          )}
          <TabsContent value="settings" className="h-full overflow-y-auto focus:outline-none">
            <SettingsTab ctx={ctx} onDeleted={onClose} />
          </TabsContent>
          {service.kind === 'database' && (
            <>
              <TabsContent value="data" className="h-full focus:outline-none">
                <DatabaseTab ctx={ctx} />
              </TabsContent>
              <TabsContent value="backups" className="h-full overflow-y-auto focus:outline-none">
                <BackupsTab ctx={ctx} />
              </TabsContent>
            </>
          )}
        </div>
      </TabsRoot>
      {/* A shell in a database is a superuser's, so the server opens it for project admins only. */}
      {terminal && !isBucket && (service.kind !== 'database' || projectAdmin) && (
        <section aria-label={`Terminal in ${service.name}`} className="absolute inset-0 z-10 flex flex-col bg-surface animate-slide-in">
          <header className="flex items-center gap-3 px-4 pt-4 pb-2 sm:px-7 sm:pt-5">
            <h2 className="flex-1 text-title font-semibold">Terminal</h2>
            <PanelClose label="Close Terminal" onClick={() => onTerminalChange(false)} />
          </header>
          <div className="min-h-0 flex-1">
            <TerminalTab ctx={ctx} />
          </div>
        </section>
      )}
      {deploymentId && !isBucket && (
        <DeploymentSheet key={deploymentId} ctx={ctx} deploymentId={deploymentId} onClose={() => onDeploymentChange(undefined)} />
      )}
    </aside>
  )
}

/** The bare X that closes the panel, or what lies over it. */
export function PanelClose({ label, onClick }: { label: string; onClick: () => void }) {
  return (
    <button
      type="button"
      aria-label={label}
      onClick={onClick}
      className="-mr-2 inline-flex size-9 shrink-0 items-center justify-center rounded-control text-fg-muted transition-colors hover:text-fg"
    >
      <X className="size-5 stroke-[1.75]" />
    </button>
  )
}
