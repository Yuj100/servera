import { Link, useRouterState } from '@tanstack/react-router'
import { ChevronLeft } from 'lucide-react'
import { cn } from '@/lib/cn'
import { openPlace, servicePlaces, volumePlaces } from '@/lib/places'
import { environmentAt, openingEnvironment, useCanvas, useProject } from '@/lib/queries'
import { useCanDeploy } from '@/lib/workspace'
import type { ProjectSearch } from './router'
import { Bar, PathStep } from './Bar'
import { backLink, pathLink, placeLink } from './barStyles'
import { EnvironmentPicker, ProjectPicker, ServicePicker } from './ProjectPickers'
import { usePageTitle } from './usePageTitle'

const PLACES = { map: 'Services', logs: 'Logs', health: 'Health', settings: 'Settings' } as const
type ProjectPlace = keyof typeof PLACES

/** The bar inside a project: its places, or those of the service or volume that is open in it. */
export function ProjectBar({ projectId }: { projectId: string }) {
  const location = useRouterState({ select: (s) => s.location })
  const search = location.search as ProjectSearch
  const project = useProject(projectId)
  const environments = project.data?.environments ?? []
  const env = environmentAt(environments, search.env)
  const canvas = useCanvas(projectId, env?.id)
  const services = canvas.data?.services ?? []
  const name = project.data?.project.name ?? ''
  const rest = location.pathname.split('/')[3]
  const place: ProjectPlace = rest === 'health' || rest === 'logs' || rest === 'settings' ? rest : 'map'

  const node = place === 'map' ? services.find((s) => (search.volume ? s.volumes.some((v) => v.id === search.volume) : s.service.id === search.service)) : undefined
  const volume = node?.volumes.find((v) => v.id === search.volume)
  const open = volume?.name ?? node?.service.name
  const deploys = useCanDeploy(projectId)
  const places = volume ? volumePlaces(node!.service.kind === 'database') : node ? servicePlaces(node.service, node.config.source.type === 'code', deploys) : []
  // An address may ask for one that is not offered: the page says why, and no other one is marked.
  const current = volume ? openPlace(places, search.tab) : node ? openPlace(servicePlaces(node.service, node.config.source.type === 'code'), search.tab) : undefined
  usePageTitle(open ?? (place === 'map' ? name : name && PLACES[place]), open || place !== 'map' ? name : undefined)

  // The environment is part of the address only when it is not the one a project opens on, and never once it is gone.
  const to = { params: { projectId }, search: { env: project.data && !env ? undefined : search.env } }
  const several = environments.length > 1
  return (
    <Bar
      level={volume?.id ?? node?.service.id ?? projectId}
      label={open ?? name}
      projectId={projectId}
      roomy={node ? 'lg' : 'md'}
      back={
        node ? (
          <Link to="/projects/$projectId" {...to} aria-label={`Back to ${name}`} className={cn(backLink, 'lg:hidden')}>
            <ChevronLeft />
          </Link>
        ) : (
          <Link to="/" aria-label="Back to Projects" className={cn(backLink, 'md:hidden')}>
            <ChevronLeft />
          </Link>
        )
      }
      path={
        name && (
          <>
            {node ? (
              <Link to="/projects/$projectId" {...to} className={pathLink}>
                <span className="truncate">{name}</span>
              </Link>
            ) : (
              <ProjectPicker projectId={projectId} name={name} />
            )}
            {/* One environment needs no name: it is the project. */}
            {env && several && (
              <span className={node ? 'hidden min-w-0 items-center lg:flex' : 'flex min-w-0 items-center'}>
                <PathStep />
                <EnvironmentPicker projectId={projectId} environments={environments} current={env} quiet={!!node} />
              </span>
            )}
            {node && (
              <>
                <span className="hidden lg:inline">
                  <PathStep />
                </span>
                <ServicePicker
                  projectId={projectId}
                  env={search.env}
                  services={services}
                  current={node}
                  volume={volume}
                  // One that is not the usual one is named also where the path has no room.
                  environment={env?.id === openingEnvironment(environments)?.id ? undefined : env}
                />
              </>
            )}
          </>
        )
      }
      places={
        node ? (
          // The one place there is needs no word.
          places.length > 1 &&
          places.map((p) => (
            <Link
              key={p.id}
              to="/projects/$projectId"
              params={{ projectId }}
              search={{ env: search.env, service: search.service, volume: search.volume, tab: p.id === places[0].id ? undefined : p.id }}
              replace
              {...placeLink(p.id === current)}
            >
              {p.label}
            </Link>
          ))
        ) : (
          <>
            <Link to="/projects/$projectId" {...to} {...placeLink(place === 'map')}>
              {PLACES.map}
            </Link>
            <Link to="/projects/$projectId/logs" {...to} {...placeLink(place === 'logs')}>
              {PLACES.logs}
            </Link>
            <Link to="/projects/$projectId/health" {...to} {...placeLink(place === 'health')}>
              {PLACES.health}
            </Link>
            <Link to="/projects/$projectId/settings/$pane" params={{ projectId, pane: 'general' }} search={to.search} {...placeLink(place === 'settings')}>
              {PLACES.settings}
            </Link>
          </>
        )
      }
    />
  )
}
