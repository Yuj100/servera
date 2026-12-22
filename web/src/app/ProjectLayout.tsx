import { Link, Outlet, useRouterState } from '@tanstack/react-router'
import { Activity, ChartNoAxesColumn, Network, Plus, ScrollText, Settings } from 'lucide-react'
import { PopoverContent, PopoverRoot, PopoverTrigger } from '@/components/ui/Popover'
import { ActivityFeed } from '@/features/project/ActivityFeed'
import { cn } from '@/lib/cn'
import { openingEnvironment, useProject } from '@/lib/queries'
import { AccountMenu } from './AccountMenu'
import { barButton } from './barButton'
import { Logo } from './Logo'
import { EnvironmentPicker, ProjectPicker } from './ProjectPickers'
import { SearchButton } from './SearchButton'
import { StateControl } from './StateControl'
import { usePageTitle } from './usePageTitle'
import { useWindowActions } from './windowActions'

const PLACES = { services: 'Services', health: 'Health', logs: 'Logs', settings: 'Settings' } as const
type Place = keyof typeof PLACES

/**
 * Inside a project (experience.md, "The places"): the bar says which project and environment this is,
 * a rail of words leads to its four places, and the place itself stands in a frame of its own.
 */
export function ProjectLayout({ projectId }: { projectId: string }) {
  const location = useRouterState({ select: (s) => s.location })
  const search = location.search as { env?: string }
  const project = useProject(projectId)
  const actions = useWindowActions()
  const environments = project.data?.environments ?? []
  const env = environments.find((e) => e.id === search.env) ?? openingEnvironment(environments)
  const name = project.data?.project.name ?? ''
  const rest = location.pathname.split('/')[3]
  const place: Place = rest === 'health' || rest === 'logs' || rest === 'settings' ? rest : 'services'
  usePageTitle(place === 'services' ? name : name && PLACES[place], place === 'services' ? undefined : name)
  // The environment is part of the address only when it is not the one a project opens on.
  const to = { params: { projectId }, search: { env: search.env } }

  return (
    <div className="flex h-full flex-col bg-bg-subtle">
      <header className="flex h-14 shrink-0 items-center gap-1 pr-2 pl-1.5 sm:pr-4 sm:pl-3">
        <Link to="/" aria-label="All projects" className="flex size-9 shrink-0 items-center justify-center rounded-control transition-colors hover:bg-surface-2">
          <Logo withText={false} />
        </Link>
        <span aria-hidden className="mx-1 h-5 w-px shrink-0 bg-border-strong sm:mx-2" />
        <div className="flex min-w-0 items-center">
          {name && <ProjectPicker projectId={projectId} name={name} />}
          {/* One environment needs no name: it is the project. */}
          {env && environments.length > 1 && (
            <>
              <span aria-hidden className="mx-0.5 shrink-0 text-title font-light text-fg-subtle">
                /
              </span>
              <EnvironmentPicker projectId={projectId} environments={environments} current={env} />
            </>
          )}
        </div>
        <div className="ml-auto flex shrink-0 items-center gap-0.5 sm:gap-1.5">
          {env && <ActivityButton projectId={projectId} envId={env.id} />}
          <SearchButton />
          <button type="button" onClick={actions.add} disabled={!env} aria-label="Add to this project" aria-keyshortcuts="Meta+Shift+K Control+Shift+K" className={barButton}>
            <Plus />
            <span className="hidden sm:inline">Add</span>
          </button>
          <StateControl projectId={projectId} />
        </div>
      </header>

      {/* On a phone the rail is a tab bar at the bottom, where a thumb reaches it (ADR 0049). */}
      <div className="flex min-h-0 flex-1 flex-col sm:flex-row">
        <nav
          aria-label="Project"
          className="order-last flex h-[60px] shrink-0 items-center justify-around border-t border-border px-1 sm:order-none sm:h-auto sm:w-[76px] sm:flex-col sm:justify-start sm:gap-1 sm:border-t-0 sm:px-1.5 sm:pt-1 sm:pb-3"
        >
          <Link to="/projects/$projectId" {...to} {...railLink(place === 'services')}>
            <Network />
            {PLACES.services}
          </Link>
          <Link to="/projects/$projectId/health" {...to} {...railLink(place === 'health')}>
            <ChartNoAxesColumn />
            {PLACES.health}
          </Link>
          <Link to="/projects/$projectId/logs" {...to} {...railLink(place === 'logs')}>
            <ScrollText />
            {PLACES.logs}
          </Link>
          <Link to="/projects/$projectId/settings/$pane" params={{ projectId, pane: 'general' }} search={to.search} {...railLink(place === 'settings')}>
            <Settings />
            {PLACES.settings}
          </Link>
          <div className="flex w-16 justify-center sm:mt-auto sm:w-auto">
            <AccountMenu />
          </div>
        </nav>
        <main
          id="main"
          className="relative min-h-0 min-w-0 flex-1 overflow-hidden border-t border-border bg-bg sm:mr-2 sm:mb-2 sm:rounded-card sm:border"
        >
          <Outlet />
        </main>
      </div>
    </div>
  )
}

/** A place of the project in the rail: its icon with its word under it. */
const railLink = (current: boolean) => ({
  'aria-current': current ? ('page' as const) : undefined,
  className: cn(
    'flex h-12 w-16 flex-col items-center justify-center gap-1 rounded-control text-micro font-medium transition-colors sm:h-[52px] [&>svg]:size-5 [&>svg]:stroke-[1.75]',
    current ? 'text-fg sm:bg-surface-3' : 'text-fg-muted hover:text-fg sm:hover:bg-surface-2',
  ),
})

/** What happened lately in this environment: each service's latest deployments, newest first. */
function ActivityButton({ projectId, envId }: { projectId: string; envId: string }) {
  return (
    <PopoverRoot>
      <PopoverTrigger aria-label="Activity" className={barButton}>
        <Activity />
        <span className="hidden lg:inline">Activity</span>
      </PopoverTrigger>
      <PopoverContent align="end" className="w-96">
        <h2 className="px-5 pt-4 pb-3 text-lead font-semibold">Activity</h2>
        <ActivityFeed projectId={projectId} envId={envId} />
      </PopoverContent>
    </PopoverRoot>
  )
}
