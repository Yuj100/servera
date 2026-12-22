import { Link, useNavigate } from '@tanstack/react-router'
import { ArrowUpDown, Check, ChevronDown, LayoutGrid, List, Plus, Search, Star } from 'lucide-react'
import { useEffect, useMemo, useRef, useState } from 'react'
import { ProjectMap } from '@/features/project/ProjectMap'
import { ProjectLogo } from '@/components/ProjectLogo'
import { ServiceIcon } from '@/components/ServiceIcon'
import { UpdateNotice } from './UpdateNotice'
import { RecentlyDeletedLink } from '@/features/deleted/RecentlyDeleted'
import { OffsiteNotice } from '@/features/welcome/OffsiteNotice'
import { SetupChecklist } from '@/features/welcome/SetupChecklist'
import { Button } from '@/components/ui/Button'
import { ErrorState } from '@/components/ui/EmptyState'
import { Kbd } from '@/components/ui/Kbd'
import { Tooltip } from '@/components/ui/Tooltip'
import { MenuContent, MenuItem, MenuRoot, MenuTrigger } from '@/components/ui/Menu'
import { Skeleton } from '@/components/ui/Skeleton'
import { errorMessage } from '@/lib/api'
import { cn } from '@/lib/cn'
import { useToggleFavorite } from '@/lib/favorites'
import { relativeTime } from '@/lib/format'
import { deploymentStatusInfo } from '@/lib/status'
import { useMediaQuery } from '@/lib/mediaQuery'
import { isTypingTarget } from '@/lib/platform'
import { useProjects } from '@/lib/queries'
import { lastStage, stageStyle } from '@/lib/stage'
import { useWorkspace } from '@/lib/workspace'
import type { EnvironmentSummary, ProjectListItem, SourceConfig } from '@/lib/types'
import { ImportRailwayDialog } from './ImportRailwayDialog'

type Sort = 'activity' | 'name' | 'created'
type View = 'grid' | 'list'
const SORTS: Record<Sort, string> = { activity: 'Recent Activity', name: 'Name', created: 'Date Created' }

function usePref<T extends string>(key: string, initial: T): [T, (v: T) => void] {
  const [v, setV] = useState<T>(() => (localStorage.getItem(key) as T | null) ?? initial)
  return [v, (next: T) => (localStorage.setItem(key, next), setV(next))]
}

/** The latest thing that happened in a project: its newest deployment, else its last edit. */
function lastActivity(p: ProjectListItem): number {
  const at = (p.preview ?? []).reduce((m, s) => Math.max(m, s.at ? new Date(s.at).getTime() : 0), 0)
  return Math.max(at, new Date(p.updatedAt).getTime())
}

/**
 * Projects (experience.md, "Projects"): every project as a card with a glance at what it runs and
 * whether its services are online, starred ones first, searchable and sortable; or as a list.
 */
export function ProjectsPage() {
  const projects = useProjects()
  const toggleFavorite = useToggleFavorite()
  const [importOpen, setImportOpen] = useState(false)
  const navigate = useNavigate()
  const newProject = () => void navigate({ to: '/new' })
  const [query, setQuery] = useState('')
  const [onlyFailing, setOnlyFailing] = useState(false)
  const [sort, setSort] = usePref<Sort>('servera.projects.sort', 'activity')
  const [view, setView] = usePref<View>('servera.projects.view', 'grid')
  const search = useRef<HTMLInputElement>(null)

  // The last welcome step links here with #import or #new to open that dialog.
  useEffect(() => {
    const open = { '#import': () => setImportOpen(true), '#new': newProject }[window.location.hash]
    if (open) {
      open()
      window.history.replaceState(null, '', window.location.pathname + window.location.search)
    }
  }, [])

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.key !== '/' || e.metaKey || e.ctrlKey || isTypingTarget(e.target)) return
      e.preventDefault()
      search.current?.focus()
    }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [])

  // The current workspace's projects (ADR 0042); search and status in the bar cover every workspace.
  const { current } = useWorkspace()
  const all = useMemo(() => (projects.data ?? []).filter((p) => !current || p.workspaceId === current.id), [projects.data, current])
  const failing = all.filter((p) => p.failing > 0).length
  const list = useMemo(() => {
    const q = query.trim().toLowerCase()
    const rows = all.filter(
      (p) =>
        (!onlyFailing || p.failing > 0) &&
        (!q || p.name.toLowerCase().includes(q) || p.description.toLowerCase().includes(q) || (p.preview ?? []).some((s) => s.name.toLowerCase().includes(q))),
    )
    const by: Record<Sort, (a: ProjectListItem, b: ProjectListItem) => number> = {
      activity: (a, b) => lastActivity(b) - lastActivity(a),
      name: (a, b) => a.name.localeCompare(b.name),
      created: (a, b) => new Date(b.createdAt).getTime() - new Date(a.createdAt).getTime(),
    }
    return rows.sort(by[sort])
  }, [all, query, onlyFailing, sort])
  const starred = list.filter((p) => p.favorite)
  const rest = list.filter((p) => !p.favorite)

  return (
    <div className="h-full overflow-y-auto">
      <div className="mx-auto max-w-[1240px] px-4 sm:px-8 lg:px-10 pt-8 pb-24">
        <h1 className="sr-only">Projects</h1>
        <UpdateNotice />
        <SetupChecklist />
        <OffsiteNotice />
        {all.length > 0 && (
          <div className="mb-6 flex flex-wrap items-center gap-2 text-body sm:mb-8">
            <div className="relative w-full sm:w-56 lg:w-72">
              <Search className="pointer-events-none absolute top-1/2 left-3 size-3.5 -translate-y-1/2 text-fg-subtle" aria-hidden />
              <input
                ref={search}
                aria-label="Filter projects"
                placeholder={`Filter ${all.length} projects`}
                value={query}
                onChange={(e) => setQuery(e.target.value)}
                onKeyDown={(e) => {
                  if (e.key === 'Escape') {
                    setQuery('')
                    e.currentTarget.blur()
                  }
                }}
                className="h-9 w-full rounded-control bg-[var(--field)] pr-9 pl-8.5 text-body shadow-[inset_0_0_0_1px_var(--border-strong)] outline-none placeholder:text-fg-subtle focus:shadow-[inset_0_0_0_1px_var(--fg-subtle),0_0_0_4px_var(--accent-soft)]"
              />
              {!query && <span className="hidden pointer-fine:contents"><Kbd className="pointer-events-none absolute top-1/2 right-2.5 -translate-y-1/2">/</Kbd></span>}
            </div>
            {failing > 0 && (
              <button
                type="button"
                aria-pressed={onlyFailing}
                onClick={() => setOnlyFailing((v) => !v)}
                className={cn(
                  'inline-flex h-9 items-center gap-2 rounded-control px-3 font-medium transition-colors',
                  onlyFailing ? 'bg-surface-3 text-fg' : 'text-fg-muted hover:bg-surface-2 hover:text-fg',
                )}
              >
                <span className="size-2 rounded-full bg-danger" aria-hidden />
                {failing} failing
              </button>
            )}
            <MenuRoot>
              <MenuTrigger className="inline-flex h-9 items-center gap-1.5 rounded-control px-3 font-medium text-fg-muted hover:bg-surface-2 hover:text-fg data-[state=open]:bg-surface-2">
                <ArrowUpDown className="size-3.5" />
                {SORTS[sort]}
                <ChevronDown className="hidden size-3.5 sm:block" />
              </MenuTrigger>
              <MenuContent align="start">
                {(Object.keys(SORTS) as Sort[]).map((k) => (
                  <MenuItem key={k} onSelect={() => setSort(k)}>
                    <span className="flex-1">{SORTS[k]}</span>
                    {sort === k && <Check className="size-3.5" />}
                  </MenuItem>
                ))}
              </MenuContent>
            </MenuRoot>
            <div className="ml-auto flex items-center gap-2">
              <div className="hidden h-9 items-center rounded-control bg-surface-2 p-0.5 sm:flex" role="radiogroup" aria-label="View">
                {(
                  [
                    ['grid', <LayoutGrid key="g" className="size-4" />, 'Grid'],
                    ['list', <List key="l" className="size-4" />, 'List'],
                  ] as const
                ).map(([id, icon, label]) => (
                  <button
                    key={id}
                    type="button"
                    role="radio"
                    aria-checked={view === id}
                    aria-label={label}
                    title={label}
                    onClick={() => setView(id)}
                    className={cn('inline-flex h-8 w-9 items-center justify-center rounded-control transition-colors', view === id ? 'bg-surface-3 text-fg' : 'text-fg-muted hover:text-fg')}
                  >
                    {icon}
                  </button>
                ))}
              </div>
              <Button variant="primary" icon={<Plus className="size-4" />} onClick={newProject}>
                New
              </Button>
            </div>
          </div>
        )}

        {projects.isPending ? (
          <div className="mt-[68px] grid grid-cols-[repeat(auto-fill,minmax(min(280px,100%),1fr))] lg:grid-cols-[repeat(auto-fill,minmax(320px,1fr))] gap-5" role="status" aria-label="Loading projects">
            {Array.from({ length: 6 }, (_, i) => (
              <Skeleton key={i} className="h-[276px] rounded-panel" />
            ))}
          </div>
        ) : projects.isError ? (
          <ErrorState message={errorMessage(projects.error)} onRetry={() => void projects.refetch()} />
        ) : all.length === 0 ? (
          <FirstRun
            onNew={newProject}
            // A new workspace of someone with projects elsewhere is not their first app.
            workspace={(projects.data ?? []).length > 0 ? current?.name : undefined}
          />
        ) : list.length === 0 ? (
          <p className="py-20 text-center text-lead text-fg-muted">No projects match “{query}”.</p>
        ) : (
          <div className="flex flex-col gap-10">
            {starred.length > 0 && (
              <ProjectGroup title="Favorites" projects={starred} view={view} onStar={toggleFavorite} />
            )}
            {rest.length > 0 && (
              <ProjectGroup title={starred.length ? 'All Projects' : undefined} projects={rest} view={view} onStar={toggleFavorite} />
            )}
          </div>
        )}
        <RecentlyDeletedLink className="mt-8 flex justify-center" />
      </div>
      <ImportRailwayDialog open={importOpen} onOpenChange={setImportOpen} />
    </div>
  )
}

// ---- pieces -----------------------------------------------------------------------------------

const statusDot: Record<string, string> = {
  failed: 'bg-danger',
  crashed: 'bg-danger',
  queued: 'bg-warning',
  building: 'bg-warning',
  deploying: 'bg-warning',
}

type Preview = NonNullable<ProjectListItem['preview']>[number]

/**
 * The services a preview of `slots` tiles shows. When there are more, the last tile is "+N", so the
 * grid keeps its shape; failing and deploying services are among the ones shown, in their order.
 */
function fitPreview(services: Preview[], slots: number): { shown: Preview[]; more: number } {
  if (services.length <= slots) return { shown: services, more: 0 }
  const room = slots - 1
  const rank = (p: Preview) => (p.status === 'failed' || p.status === 'crashed' ? 0 : statusDot[p.status ?? ''] ? 1 : 2)
  const keep = new Set([...services].sort((a, b) => rank(a) - rank(b)).slice(0, room))
  return { shown: services.filter((p) => keep.has(p)), more: services.length - room }
}

type Star = (p: ProjectListItem) => void

function ProjectGroup({ title, projects, view, onStar }: { title?: string; projects: ProjectListItem[]; view: View; onStar: Star }) {
  // A phone has no room for the table's columns: always cards there.
  const narrow = useMediaQuery('(max-width: 639px)')
  return (
    <section>
      {title && <h2 className="mb-4 px-1 text-body font-semibold text-fg-muted">{title}</h2>}
      {view === 'grid' || narrow ? (
        <ul className="grid grid-cols-[repeat(auto-fill,minmax(min(280px,100%),1fr))] lg:grid-cols-[repeat(auto-fill,minmax(320px,1fr))] gap-5">
          {projects.map((p) => (
            // Each card keeps its name across the move between groups, so it glides there.
            <li key={p.id} style={{ viewTransitionName: `project-${p.id}` }} className="project-row">
              <ProjectCard project={p} onStar={() => onStar(p)} />
            </li>
          ))}
        </ul>
      ) : (
        <ProjectTable projects={projects} onStar={onStar} />
      )}
    </section>
  )
}

/** A service as its bare logo in the list; hover names it, a click opens it in its project. */
function ServiceMark({ projectId, s }: { projectId: string; s: Preview }) {
  const dot = statusDot[s.status]
  const state = !s.status ? 'Not deployed' : s.status === 'removed' ? 'Stopped' : deploymentStatusInfo(s.status).label
  return (
    <Tooltip content={`${s.name} · ${state}`}>
      <Link
        to="/projects/$projectId"
        params={{ projectId }}
        search={{ service: s.id }}
        aria-label={`Open ${s.name}, ${state}`}
        className={cn('relative z-10 flex size-8 shrink-0 items-center justify-center rounded-control transition-colors hover:bg-surface-3', (!s.status || s.status === 'removed') && 'opacity-50 saturate-0')}
      >
        <ServiceIcon
          service={{ kind: s.kind, template: s.template, icon: s.icon }}
          source={{ type: s.sourceType, repo: s.repo } as SourceConfig}
          size="sm"
          className="size-[22px] [&_img]:size-[22px] [&_span]:size-[22px] [&_svg]:size-5"
        />
        {dot && <span aria-hidden className={cn('absolute top-0.5 right-0.5 size-[7px] rounded-full ring-2 ring-bg', dot, dot === 'bg-warning' && 'animate-pulse-dot')} />}
      </Link>
    </Tooltip>
  )
}

/**
 * How a project is, in words: "Online", or what is wrong and where ("api failed · staging"). The
 * environment is named when there is more than one to mix up.
 */
function EnvLine({ envs, services = [] }: { envs: EnvironmentSummary[]; services?: Preview[] }) {
  if (envs.length === 0) return <span className="text-fg-subtle">No environments</span>
  const worst = [...envs].sort((a, b) => b.failing - a.failing || b.deploying - a.deploying)[0]
  const main = worst.failing || worst.deploying ? worst : envs[0]
  const named = (states: string[]) => {
    const hit = services.filter((s) => states.includes(s.status))
    return hit.length === 1 ? hit[0].name : undefined
  }
  const off = main.services - main.running
  const [tone, text] = main.failing
    ? ['bg-danger', main.failing === 1 ? `${named(['failed', 'crashed']) ?? '1 service'} failed` : `${main.failing} failed`]
    : main.deploying
      ? ['bg-warning animate-pulse-dot', main.deploying === 1 ? `${named(['queued', 'building', 'deploying', 'waiting', 'moving']) ?? '1 service'} deploying` : `${main.deploying} deploying`]
      : main.services === 0
        ? ['bg-fg-subtle', 'Empty']
        : main.running === 0
          ? ['bg-fg-subtle', 'Stopped']
          : off > 0
            ? ['bg-success', `${main.running} of ${main.services} online`]
            : ['bg-success', 'Online']
  return (
    <span className="flex min-w-0 items-center gap-2">
      <span className={cn('size-[7px] shrink-0 rounded-full', tone)} aria-hidden />
      <span className="truncate">
        <span className={main.failing ? 'text-danger' : undefined}>{text}</span>
        {envs.length > 1 && <span className="text-fg-subtle" title={envs.map((e) => e.name).join(', ')}> · {main.name} +{envs.length - 1}</span>}
      </span>
    </span>
  )
}

function StarButton({ on, onClick, name }: { on: boolean; onClick: () => void; name: string }) {
  return (
    <button
      type="button"
      aria-pressed={on}
      aria-label={on ? `Remove ${name} from favorites` : `Add ${name} to favorites`}
      title={on ? 'Remove from Favorites' : 'Add to Favorites'}
      onClick={(e) => {
        e.preventDefault()
        e.stopPropagation()
        onClick()
      }}
      className={cn(
        'pointer-events-auto relative z-10 inline-flex size-8 shrink-0 items-center justify-center rounded-control transition-[opacity,color,background-color] hover:bg-surface-3',
        on ? 'text-warning' : 'text-fg-subtle opacity-0 group-hover:opacity-100 focus-visible:opacity-100 hover:text-fg',
      )}
    >
      <Star className={cn('size-4', on && 'fill-current')} />
    </button>
  )
}

/**
 * A project as its canvas shows it, from afar: opening it comes closer to the same picture. Under
 * the map its name, and in words whether it is well.
 */
function ProjectCard({ project: p, onStar }: { project: ProjectListItem; onStar: () => void }) {
  const services = p.preview ?? []
  return (
    <article className="project-card group relative flex flex-col overflow-hidden rounded-panel bg-bg shadow-[inset_0_0_0_1px_var(--border)] transition-shadow duration-200 hover:shadow-[inset_0_0_0_1px_var(--border-strong),0_18px_40px_-28px_rgb(0_0_0/0.5)]">
      {/* The whole card opens the project; the star and the services sit above this link. */}
      <Link to="/projects/$projectId" params={{ projectId: p.id }} search={{}} aria-label={`Open ${p.name}`} className="absolute inset-0 z-[1] rounded-panel" />
      <div data-stage={p.id} style={stageStyle(lastStage() === p.id)} className="project-dots pointer-events-none relative z-[2] h-[212px]">
        <ProjectMap projectId={p.id} services={services} connections={p.connections} />
      </div>
      <div className="pointer-events-none relative z-[2] flex items-center gap-3 px-4 pt-1.5 pb-4">
        {p.logo && <ProjectLogo logo={p.logo} size="lg" />}
        <div className="min-w-0 flex-1">
          <h3 className="truncate text-subtitle leading-snug font-semibold">{p.name}</h3>
          <p className="mt-0.5 flex min-w-0 items-center text-caption text-fg-muted">
            <EnvLine envs={p.environments ?? []} services={services} />
          </p>
        </div>
        <span className="shrink-0 self-end text-caption text-fg-subtle">{relativeTime(new Date(lastActivity(p)).toISOString())}</span>
        <span className="absolute top-0.5 right-2.5">
          <StarButton on={p.favorite} onClick={onStar} name={p.name} />
        </span>
      </div>
    </article>
  )
}

const TABLE_COLS = 'grid-cols-[minmax(0,1.6fr)_minmax(0,1.4fr)_minmax(0,1.4fr)_7rem_2rem]'

function ProjectTable({ projects, onStar }: { projects: ProjectListItem[]; onStar: Star }) {
  // Without a logo of its own a project's mark is the same as the next one's: a column of them says
  // nothing, so it shows only where someone set one.
  const logos = projects.some((p) => p.logo)
  return (
    <div className="overflow-hidden rounded-panel shadow-[inset_0_0_0_1px_var(--border)]">
      <div className={cn('grid gap-4 border-b border-border px-5 py-3 text-caption font-medium text-fg-subtle', TABLE_COLS)}>
        <span>Project</span>
        <span>Services</span>
        <span>Status</span>
        <span className="text-right">Activity</span>
        <span />
      </div>
      <ul className="divide-y divide-border">
        {projects.map((p) => {
          const services = p.preview ?? []
          const fit = fitPreview(services, 6)
          return (
            <li key={p.id} style={{ viewTransitionName: `project-${p.id}` }} className="project-row group relative">
              <Link to="/projects/$projectId" params={{ projectId: p.id }} search={{}} aria-label={`Open ${p.name}`} className="absolute inset-0 transition-colors hover:bg-surface-3/40" />
              <div className={cn('pointer-events-none relative grid items-center gap-4 px-5 py-3.5', TABLE_COLS)}>
                <span className="flex min-w-0 items-center gap-3">
                  {logos && <ProjectLogo logo={p.logo} size="lg" />}
                  <span className="min-w-0">
                    <span className="block truncate text-lead font-medium">{p.name}</span>
                    {p.description && <span className="block truncate text-caption text-fg-muted">{p.description}</span>}
                  </span>
                </span>
                <span className="pointer-events-auto -ml-1.5 flex min-w-0 items-center gap-0.5">
                  {fit.shown.map((s) => (
                    <ServiceMark key={s.id} projectId={p.id} s={s} />
                  ))}
                  {fit.more > 0 && <span className="ml-1.5 text-caption text-fg-subtle tabular-nums">+{fit.more}</span>}
                  {services.length === 0 && <span className="ml-1.5 text-caption text-fg-subtle">None</span>}
                </span>
                <span className="min-w-0 text-caption text-fg-muted">
                  <EnvLine envs={p.environments ?? []} services={services} />
                </span>
                <span className="text-right text-caption text-fg-subtle">{relativeTime(new Date(lastActivity(p)).toISOString())}</span>
                <span className="pointer-events-auto">
                  <StarButton on={p.favorite} onClick={() => onStar(p)} name={p.name} />
                </span>
              </div>
            </li>
          )
        })}
      </ul>
    </div>
  )
}

/**
 * An empty installation, or an empty workspace of someone with projects elsewhere: one way in, to
 * the screen that starts every kind of project (a repository, an image, a database, a function, or
 * a project imported from Railway).
 */
function FirstRun({ onNew, workspace }: { onNew: () => void; workspace?: string }) {
  return (
    <div className="mx-auto mt-24 flex max-w-md flex-col items-center text-center animate-rise">
      <h2 className="text-heading font-semibold tracking-[-0.01em]">{workspace ? `${workspace} has no projects yet` : 'Put your first app online'}</h2>
      <p className="mt-2 text-subtitle leading-relaxed text-fg-muted">
        {workspace ? 'Start one here, or move a project in from its settings.' : 'A project holds an app and everything it needs.'}
      </p>
      <Button variant="primary" icon={<Plus className="size-4" />} className="mt-8" onClick={onNew}>
        New Project
      </Button>
    </div>
  )
}
