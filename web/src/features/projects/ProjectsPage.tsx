import { Link, useNavigate } from '@tanstack/react-router'
import { Check, ListFilter, Plus, Star } from 'lucide-react'
import { useEffect, useMemo, useState } from 'react'
import { Page } from '@/components/Page'
import { Group } from '@/components/Pane'
import { ProjectLogo } from '@/components/ProjectLogo'
import { Button } from '@/components/ui/Button'
import { ErrorState } from '@/components/ui/EmptyState'
import { IconButton } from '@/components/ui/IconButton'
import { MenuContent, MenuItem, MenuRoot, MenuSeparator, MenuTrigger } from '@/components/ui/Menu'
import { Skeleton } from '@/components/ui/Skeleton'
import { RecentlyDeletedLink } from '@/features/deleted/RecentlyDeleted'
import { ProjectMap } from '@/features/project/ProjectMap'
import { errorMessage } from '@/lib/api'
import { cn } from '@/lib/cn'
import { useToggleFavorite } from '@/lib/favorites'
import { relativeTime } from '@/lib/format'
import { useMediaQuery } from '@/lib/mediaQuery'
import { useProjects } from '@/lib/queries'
import { lastStage, stageStyle } from '@/lib/stage'
import type { ProjectListItem } from '@/lib/types'
import { useWorkspace } from '@/lib/workspace'
import { ImportRailwayDialog } from './ImportRailwayDialog'
import { projectNote, type ProjectNote } from './projectNote'

type Sort = 'activity' | 'name' | 'created'
type View = 'grid' | 'list'
const SORTS: Record<Sort, string> = { activity: 'Recent Activity', name: 'Name', created: 'Date Created' }

/** From this many projects on, their order and form can be chosen. */
const MANY = 9

function usePref<T extends string>(key: string, initial: T): [T, (v: T) => void] {
  const [v, setV] = useState<T>(() => (localStorage.getItem(key) as T | null) ?? initial)
  return [v, (next: T) => (localStorage.setItem(key, next), setV(next))]
}

/** The latest thing that happened in a project: its newest deployment, else its last edit. */
function lastActivity(p: ProjectListItem): number {
  const at = (p.preview ?? []).reduce((m, s) => Math.max(m, s.at ? new Date(s.at).getTime() : 0), 0)
  return Math.max(at, new Date(p.updatedAt).getTime())
}

const ORDER: Record<Sort, (a: ProjectListItem, b: ProjectListItem) => number> = {
  activity: (a, b) => lastActivity(b) - lastActivity(a),
  name: (a, b) => a.name.localeCompare(b.name),
  created: (a, b) => new Date(b.createdAt).getTime() - new Date(a.createdAt).getTime(),
}

/** Projects (experience.md, "Projects"): each as its map, seen from afar, and its name. */
export function ProjectsPage() {
  const projects = useProjects()
  const navigate = useNavigate()
  // Links from guides and older versions open the import with #import.
  const [importOpen, setImportOpen] = useState(() => window.location.hash === '#import')
  const [sort, setSort] = usePref<Sort>('servera.projects.sort', 'activity')
  const [view, setView] = usePref<View>('servera.projects.view', 'grid')
  const { current } = useWorkspace()

  useEffect(() => {
    if (window.location.hash) window.history.replaceState(null, '', window.location.pathname + window.location.search)
  }, [])

  // The current workspace's projects (ADR 0042); Search and the state cover every workspace.
  const all = useMemo(() => (projects.data ?? []).filter((p) => !current || p.workspaceId === current.id), [projects.data, current])
  const list = useMemo(
    () => [...all].sort((a, b) => Number(b.favorite) - Number(a.favorite) || ORDER[all.length < MANY ? 'activity' : sort](a, b)),
    [all, sort],
  )
  const phone = useMediaQuery('(max-width: 767px)')
  const asList = view === 'list' && all.length >= MANY && !phone

  return (
    <Page width="wide" className="relative">
      <h1 className="sr-only">Projects</h1>
      {all.length >= MANY && (
        <MenuRoot>
          <MenuTrigger asChild>
            <IconButton label="Sort and View" size="sm" className="absolute top-1 right-3 sm:right-7">
              <ListFilter className="size-[18px]" />
            </IconButton>
          </MenuTrigger>
          <MenuContent>
            {(Object.keys(SORTS) as Sort[]).map((s) => (
              <MenuItem key={s} icon={<Check className={cn(sort !== s && 'opacity-0')} />} onSelect={() => setSort(s)}>
                {SORTS[s]}
              </MenuItem>
            ))}
            {!phone && (
              <>
                <MenuSeparator />
                <MenuItem icon={<Check className={cn(!asList && 'opacity-0')} />} onSelect={() => setView(asList ? 'grid' : 'list')}>
                  Show as List
                </MenuItem>
              </>
            )}
          </MenuContent>
        </MenuRoot>
      )}

      {projects.isPending ? (
        <div className={grid} role="status" aria-label="Loading projects">
          {Array.from({ length: 6 }, (_, i) => (
            <Skeleton key={i} className="h-[212px] rounded-card" />
          ))}
        </div>
      ) : projects.isError ? (
        <ErrorState message={errorMessage(projects.error)} onRetry={() => void projects.refetch()} />
      ) : all.length === 0 ? (
        <First
          onNew={() => void navigate({ to: '/new' })}
          // A new workspace of someone with projects elsewhere is not their first app.
          workspace={(projects.data ?? []).length > 0 ? current?.name : undefined}
        />
      ) : asList ? (
        <Group>
          {list.map((p) => (
            <ProjectRow key={p.id} project={p} />
          ))}
        </Group>
      ) : (
        <ul className={grid}>
          {list.map((p) => (
            // Each card keeps its name when the order changes, so it glides to its new place.
            <li key={p.id} style={{ viewTransitionName: `project-${p.id}` }} className="project-row">
              <ProjectCard project={p} />
            </li>
          ))}
        </ul>
      )}
      <RecentlyDeletedLink className="mt-10 flex justify-center" />
      <ImportRailwayDialog open={importOpen} onOpenChange={setImportOpen} />
    </Page>
  )
}

const grid = 'grid grid-cols-[repeat(auto-fill,minmax(min(300px,100%),1fr))] gap-x-5 gap-y-8'

// ---- pieces -----------------------------------------------------------------------------------

/**
 * A project as its map shows it, from afar: opening it comes closer to the same picture. Under it the
 * name and its dot, and words only when there is something to say.
 */
function ProjectCard({ project: p }: { project: ProjectListItem }) {
  const note = projectNote(p)
  return (
    <article className="project-card group relative">
      {/* The whole card opens the project; the star and the services sit above this link. */}
      <Link to="/projects/$projectId" params={{ projectId: p.id }} search={{}} aria-label={[p.name, note.text ?? note.label].join(', ')} className="absolute inset-0 z-[1] rounded-card" />
      <div
        data-stage={p.id}
        style={stageStyle(lastStage() === p.id)}
        className="pane pointer-events-none relative z-[2] h-[212px] overflow-hidden transition-[box-shadow] duration-surface group-hover:shadow-[inset_0_0_0_1.5px_var(--border-strong)]"
      >
        <ProjectMap projectId={p.id} services={p.preview ?? []} connections={p.connections} />
      </div>
      <div className="pointer-events-none relative z-[2] flex h-11 items-center gap-2.5 px-1 pt-1.5">
        {p.logo && <ProjectLogo logo={p.logo} />}
        <h2 className="min-w-0 truncate text-lead font-semibold tracking-[-0.01em]">{p.name}</h2>
        <StarButton project={p} />
        <Note note={note} className="ml-auto" />
      </div>
    </article>
  )
}

/** The dot that says how a project is, and before it what is wrong or under way, in words. */
function Note({ note, className }: { note: ProjectNote; className?: string }) {
  return (
    <span className={cn('flex shrink-0 items-center gap-2 text-caption', className)}>
      {note.text && <span className={note.tone === 'danger' ? 'text-danger' : note.tone === 'warning' ? 'text-warning' : 'text-fg-muted'}>{note.text}</span>}
      <span
        role={note.text ? undefined : 'img'}
        aria-label={note.text ? undefined : note.label}
        title={note.text ? undefined : note.label}
        className={cn('size-2 rounded-full', dot[note.tone], note.busy && 'animate-pulse-dot')}
      />
    </span>
  )
}

const dot = { success: 'bg-success', warning: 'bg-warning', danger: 'bg-danger', neutral: 'bg-fg-subtle/60' }

function StarButton({ project: p }: { project: ProjectListItem }) {
  const toggle = useToggleFavorite()
  return (
    <button
      type="button"
      aria-pressed={p.favorite}
      aria-label={p.favorite ? `Remove ${p.name} from favorites` : `Add ${p.name} to favorites`}
      title={p.favorite ? 'Remove from Favorites' : 'Add to Favorites'}
      onClick={() => toggle(p)}
      className={cn(
        'pointer-events-auto relative z-10 -ml-1.5 inline-flex size-8 shrink-0 items-center justify-center rounded-full transition-[opacity,color] hover:text-fg',
        p.favorite ? 'text-fg' : 'text-fg-subtle opacity-0 group-hover:opacity-100 focus-visible:opacity-100 pointer-coarse:hidden',
      )}
    >
      <Star className={cn('size-3.5', p.favorite && 'fill-current')} />
    </button>
  )
}

/** The same as one line, for someone with more projects than cards read well. */
function ProjectRow({ project: p }: { project: ProjectListItem }) {
  const note = projectNote(p)
  return (
    <div style={{ viewTransitionName: `project-${p.id}` }} className="project-row group relative flex min-h-[52px] items-center gap-3 px-5 transition-colors hover:bg-surface-2/70">
      <Link to="/projects/$projectId" params={{ projectId: p.id }} search={{}} aria-label={[p.name, note.text ?? note.label].join(', ')} className="absolute inset-0 focus-visible:-outline-offset-2" />
      {p.logo && <ProjectLogo logo={p.logo} />}
      <span className="min-w-0 truncate text-body font-medium">{p.name}</span>
      <StarButton project={p} />
      <Note note={note} className="ml-auto" />
      <span className="w-24 shrink-0 text-right text-caption text-fg-subtle tabular-nums">{relativeTime(new Date(lastActivity(p)).toISOString())}</span>
    </div>
  )
}

/** An empty installation, or an empty workspace of someone with projects elsewhere: one way in. */
function First({ onNew, workspace }: { onNew: () => void; workspace?: string }) {
  return (
    <div className="flex min-h-[60vh] flex-col items-center justify-center text-center animate-rise">
      <h2 className="text-display leading-tight font-semibold tracking-[-0.025em] text-balance max-sm:text-heading">{workspace ? `Nothing in ${workspace} yet` : 'Put your first app online'}</h2>
      <Button variant="primary" size="lg" icon={<Plus className="size-[18px]" />} className="mt-8" onClick={onNew}>
        New Project
      </Button>
    </div>
  )
}
