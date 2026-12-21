import * as RT from '@radix-ui/react-tabs'
import { ExternalLink, X } from 'lucide-react'
import { useEffect, useState } from 'react'
import { toast } from 'sonner'
import type { ServiceTab } from '@/app/router'
import { ServiceIcon } from '@/components/ServiceIcon'
import { TabsContent, TabsRoot } from '@/components/ui/Tabs'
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

/** The sections a service shows, in order: the first one always answers "is it OK?". */
function sectionsFor(kind: string, standby = false, projectAdmin = false, isFunction = false): Array<{ id: ServiceTab; label: string }> {
  if (kind === 'bucket') {
    return [
      { id: 'overview', label: 'Overview' },
      { id: 'settings', label: 'Settings' },
    ]
  }
  if (kind === 'database') {
    return [
      { id: 'overview', label: 'Overview' },
      { id: 'database', label: 'Database' },
      // A standby's backups are its database's (ADR 0032).
      ...(standby ? [] : [{ id: 'backups' as ServiceTab, label: 'Backups' }]),
      { id: 'logs', label: 'Logs' },
      // A shell in a database is a superuser's, so the server opens it for project admins only.
      ...(projectAdmin ? [{ id: 'terminal' as ServiceTab, label: 'Terminal' }] : []),
      { id: 'variables', label: 'Variables' },
      { id: 'settings', label: 'Settings' },
    ]
  }
  return [
    { id: 'overview', label: 'Overview' },
    // A function's files (ADR 0067), next to whether it runs.
    ...(isFunction ? [{ id: 'code' as ServiceTab, label: 'Code' }] : []),
    { id: 'deployments', label: 'Deployments' },
    { id: 'logs', label: 'Logs' },
    { id: 'terminal', label: 'Terminal' },
    { id: 'variables', label: 'Variables' },
    { id: 'settings', label: 'Settings' },
  ]
}

/** Old links and the palette still name these sections; they live elsewhere now. */
const aliases: Partial<Record<ServiceTab, ServiceTab>> = { metrics: 'overview', bucket: 'overview' }

/**
 * The inspector (experience.md): the selected service, beside the canvas so the context stays in
 * view. A segmented control switches its sections; their numbers on the keyboard too.
 */
export function ServicePanel({
  projectId,
  environment,
  node,
  allServices,
  tab,
  onTabChange,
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
  const tabs = sectionsFor(service.kind, !!service.standbyOf, projectAdmin, config.source.type === 'code')
  const wanted = aliases[tab] ?? tab
  const activeTab = tabs.some((t) => t.id === wanted) ? wanted : tabs[0].id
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
        'absolute inset-0 z-40 flex flex-col overflow-hidden bg-surface animate-slide-in transition-[width] duration-300 ease-out sm:inset-3 sm:rounded-panel sm:shadow-[0_30px_80px_-20px_rgb(0_0_0/0.45),0_0_0_0.5px_var(--border-strong)] lg:left-auto',
        // Data needs room: the Database tab widens the sheet; the canvas stays in view on the left.
        activeTab === 'database' || activeTab === 'code' ? 'lg:w-[clamp(640px,74vw,1320px)]' : 'lg:w-[clamp(560px,58vw,1040px)]',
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
        <button
          type="button"
          aria-label="Close (Esc)"
          onClick={onClose}
          className="-mr-1.5 inline-flex size-9 shrink-0 items-center justify-center text-fg-muted transition-colors hover:text-fg"
        >
          <X className="size-6 stroke-[1.75]" />
        </button>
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
        {/* Text tabs over a hairline, the selected one underlined: the panel's one row of navigation. */}
        <RT.List aria-label="Service sections" className="flex items-end gap-5 overflow-x-auto border-b border-border px-4 [scrollbar-width:none] sm:gap-6 sm:px-7">
          {tabs.map((t, i) => (
            <RT.Trigger
              key={t.id}
              value={t.id}
              title={`${t.label} (${i + 1})`}
              className={cn(
                'relative flex h-11 shrink-0 items-center gap-1.5 text-lead font-medium text-fg-muted transition-colors hover:text-fg',
                'after:absolute after:inset-x-0 after:-bottom-px after:h-[2px] after:rounded-full after:bg-transparent after:transition-colors',
                'data-[state=active]:text-fg data-[state=active]:after:bg-fg',
              )}
            >
              {t.label}
              {((t.id === 'variables' && changes.variables) || (t.id === 'settings' && changes.settings)) && (
                <span aria-label="changed" className="size-1.5 rounded-full bg-change" />
              )}
            </RT.Trigger>
          ))}
        </RT.List>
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
              <TabsContent value="terminal" className="h-full focus:outline-none">
                <TerminalTab ctx={ctx} />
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
              <TabsContent value="database" className="h-full focus:outline-none">
                <DatabaseTab ctx={ctx} />
              </TabsContent>
              <TabsContent value="backups" className="h-full overflow-y-auto focus:outline-none">
                <BackupsTab ctx={ctx} />
              </TabsContent>
            </>
          )}
        </div>
      </TabsRoot>
      {deploymentId && !isBucket && (
        <DeploymentSheet key={deploymentId} ctx={ctx} deploymentId={deploymentId} onClose={() => onDeploymentChange(undefined)} />
      )}
    </aside>
  )
}
