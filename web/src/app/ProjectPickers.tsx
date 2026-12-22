import { useRouter, useRouterState } from '@tanstack/react-router'
import { GitPullRequest, HardDrive, Plus } from 'lucide-react'
import { useState } from 'react'
import { ProjectLogo } from '@/components/ProjectLogo'
import { ServiceIcon } from '@/components/ServiceIcon'
import { NewEnvironmentDialog } from '@/features/project/EnvironmentSwitcher'
import { SyncEnvironmentDialog } from '@/features/project/SyncEnvironmentDialog'
import { projectNote } from '@/features/projects/projectNote'
import { address, projectAddress } from '@/features/search/lines'
import { cn } from '@/lib/cn'
import { byUse } from '@/lib/projectOrder'
import { openingEnvironment, useProjects } from '@/lib/queries'
import { serviceWord } from '@/lib/status'
import type { CanvasService, Environment, Volume } from '@/lib/types'
import { useWorkspace } from '@/lib/workspace'
import { pathName } from './barStyles'
import { PathMenu, type PathItem } from './PathMenu'
import type { ProjectSearch } from './router'

/** The open project, and the others of its workspace in the order they stand on Projects. */
export function ProjectPicker({ projectId, name }: { projectId: string; name: string }) {
  const all = useProjects().data ?? []
  const current = all.find((p) => p.id === projectId)
  const role = useWorkspace().workspaces.find((w) => w.id === current?.workspaceId)?.role
  const projects = all.filter((p) => p.workspaceId === current?.workspaceId).sort(byUse)
  return (
    <PathMenu
      label={`Project: ${name}. Switch project`}
      find="Search projects"
      current={projectId}
      tight={(current?.environments?.length ?? 0) > 1}
      groups={[
        projects.map((p) => ({ id: p.id, name: p.name, icon: p.logo && <ProjectLogo logo={p.logo} size="xs" />, state: projectNote(p), href: projectAddress(p.id) })),
      ]}
      actions={role === 'viewer' ? [] : [{ id: 'new', name: 'New Project', icon: <Plus />, href: '/new' }]}
    >
      <ProjectLogo logo={current?.logo} size="sm" />
      <span className="truncate">{name}</span>
    </PathMenu>
  )
}

/** The service that is open, and the others beside it, in the order of their names. */
export function ServicePicker({
  projectId,
  env,
  services,
  current,
  volume,
  environment,
}: {
  projectId: string
  env: string | undefined
  services: CanvasService[]
  current: CanvasService
  volume?: Volume
  /** Stands under the name where the path is not shown. */
  environment?: Environment
}) {
  const name = volume?.name ?? current.service.name
  const label = (
    <>
      {volume ? <HardDrive className="size-4 shrink-0 text-fg-muted" /> : <ServiceIcon service={current.service} source={current.config.source} size="xs" />}
      <span className="min-w-0 text-left">
        <span className={cn('block truncate', environment && 'max-lg:leading-tight')}>{name}</span>
        {environment && <span className="block truncate text-micro leading-tight font-normal text-fg-muted lg:hidden">{environment.preview ? `#${environment.preview.number}` : environment.name}</span>}
      </span>
    </>
  )
  if (services.length < 2) return <span className={pathName}>{label}</span>
  return (
    <PathMenu
      label={`${name}${environment ? ` in ${environment.name}` : ''}. Switch service`}
      find="Search services"
      current={volume ? undefined : current.service.id}
      groups={[
        [...services]
          .sort((a, b) => a.service.name.localeCompare(b.service.name))
          .map(({ service, config, state }) => ({
            id: service.id,
            name: service.name,
            words: service.template,
            icon: <ServiceIcon service={service} source={config.source} size="xs" />,
            state: serviceWord(state),
            href: projectAddress(projectId, { env, service: service.id }),
          })),
      ]}
    >
      {label}
    </PathMenu>
  )
}

/** The environment that is in view; another one keeps the place: the map, the logs, a service. */
export function EnvironmentPicker({ projectId, environments, current, quiet }: { projectId: string; environments: Environment[]; current: Environment; quiet: boolean }) {
  const [dialog, setDialog] = useState<'new' | 'sync' | null>(null)
  const router = useRouter()
  const location = useRouterState({ select: (s) => s.location })
  const { service, tab } = location.search as ProjectSearch
  const project = useProjects().data?.find((p) => p.id === projectId)
  const role = useWorkspace().workspaces.find((w) => w.id === project?.workspaceId)?.role
  const first = openingEnvironment(environments)?.id
  const to = (id: string) => address(location.pathname, { env: id === first ? undefined : id, service, tab: service && tab })
  const { preview } = current

  const actions: PathItem[] = [
    ...(preview ? [{ id: 'pull-request', name: 'Open Pull Request', href: preview.url, newTab: true }] : []),
    ...(role === 'viewer' ? [] : [{ id: 'sync', name: `Sync ${preview ? 'This Environment' : current.name} From…`, onSelect: () => setDialog('sync') }]),
    ...(role === 'owner' || role === 'admin' ? [{ id: 'new', name: 'New Environment…', onSelect: () => setDialog('new') }] : []),
  ]
  return (
    <>
      <PathMenu
        label={`Environment: ${current.name}. Switch environment`}
        find="Search environments"
        current={current.id}
        tight
        quiet={quiet}
        groups={[
          environments.filter((e) => !e.preview).map((e) => ({ id: e.id, name: e.name, href: to(e.id) })),
          environments
            .filter((e) => e.preview)
            .map((e) => ({ id: e.id, name: `#${e.preview!.number} ${e.preview!.title}`, words: `${e.name} ${e.preview!.headRef}`, href: to(e.id) })),
        ]}
        actions={actions}
      >
        {preview && <GitPullRequest className="size-4 shrink-0 text-fg-muted" aria-hidden />}
        <span className="truncate sm:max-w-56">
          {preview ? (
            <>
              #{preview.number}
              <span className="max-lg:hidden"> {preview.title}</span>
            </>
          ) : (
            current.name
          )}
        </span>
      </PathMenu>
      <SyncEnvironmentDialog open={dialog === 'sync'} onOpenChange={(o) => setDialog(o ? 'sync' : null)} projectId={projectId} environments={environments} target={current} />
      <NewEnvironmentDialog
        open={dialog === 'new'}
        onOpenChange={(o) => setDialog(o ? 'new' : null)}
        projectId={projectId}
        environments={environments}
        defaultFrom={current.id}
        onCreated={(id) => void router.navigate({ href: to(id) })}
      />
    </>
  )
}
