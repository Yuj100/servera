import { Link, useNavigate } from '@tanstack/react-router'
import { Plus, Star } from 'lucide-react'
import { useEffect, useMemo, useState } from 'react'
import { Page } from '@/components/Page'
import { ProjectLogo } from '@/components/ProjectLogo'
import { Button } from '@/components/ui/Button'
import { ErrorState } from '@/components/ui/EmptyState'
import { Skeleton } from '@/components/ui/Skeleton'
import { RecentlyDeletedLink } from '@/features/deleted/RecentlyDeleted'
import { ProjectMap } from '@/features/project/ProjectMap'
import { errorMessage } from '@/lib/api'
import { cn } from '@/lib/cn'
import { useToggleFavorite } from '@/lib/favorites'
import { useProjects } from '@/lib/queries'
import { lastStage, stageStyle } from '@/lib/stage'
import type { ProjectListItem } from '@/lib/types'
import { useWorkspace } from '@/lib/workspace'
import { ImportRailwayDialog } from './ImportRailwayDialog'
import { projectNote, type ProjectNote } from './projectNote'

/** The latest thing that happened in a project: its newest deployment, else its last edit. */
function lastActivity(p: ProjectListItem): number {
  const at = (p.preview ?? []).reduce((m, s) => Math.max(m, s.at ? new Date(s.at).getTime() : 0), 0)
  return Math.max(at, new Date(p.updatedAt).getTime())
}

/** Favorites first, then what was worked on last. */
const byUse = (a: ProjectListItem, b: ProjectListItem) => Number(b.favorite) - Number(a.favorite) || lastActivity(b) - lastActivity(a)

/** Projects (experience.md, "Projects"): each as its map, seen from afar, and its name. */
export function ProjectsPage() {
  const projects = useProjects()
  const navigate = useNavigate()
  // Links from guides and older versions open the import with #import.
  const [importOpen, setImportOpen] = useState(() => window.location.hash === '#import')
  const { current } = useWorkspace()

  useEffect(() => {
    if (window.location.hash) window.history.replaceState(null, '', window.location.pathname + window.location.search)
  }, [])

  // The current workspace's projects (ADR 0042); Search and the state cover every workspace.
  const list = useMemo(() => (projects.data ?? []).filter((p) => !current || p.workspaceId === current.id).sort(byUse), [projects.data, current])

  return (
    <Page width="wide">
      <h1 className="sr-only">Projects</h1>
      {projects.isPending ? (
        <div className={grid(6)} role="status" aria-label="Loading projects">
          {Array.from({ length: 6 }, (_, i) => (
            <Skeleton key={i} className="aspect-[1.7] rounded-card" />
          ))}
        </div>
      ) : projects.isError ? (
        <ErrorState message={errorMessage(projects.error)} onRetry={() => void projects.refetch()} />
      ) : list.length === 0 ? (
        <First
          onNew={() => void navigate({ to: '/new' })}
          // A new workspace of someone with projects elsewhere is not their first app.
          workspace={(projects.data ?? []).length > 0 ? current?.name : undefined}
        />
      ) : (
        <ul className={grid(list.length)}>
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

/** One or two stand in the middle; many stand closer, so that they are still seen at once. */
const grid = (n: number) =>
  cn(
    'grid gap-x-3 gap-y-5 sm:gap-x-5 sm:gap-y-8',
    n < 3
      ? 'justify-center grid-cols-[repeat(auto-fit,minmax(min(300px,100%),360px))]'
      : n > MANY
        ? 'many grid-cols-2 sm:grid-cols-[repeat(auto-fill,minmax(200px,1fr))]'
        : 'grid-cols-2 sm:grid-cols-[repeat(auto-fill,minmax(300px,1fr))]',
  )
const MANY = 12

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
        className="pane pointer-events-none relative z-[2] aspect-[1.7] overflow-hidden transition-[box-shadow] duration-surface group-hover:shadow-[inset_0_0_0_1.5px_var(--border-strong)]"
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

/** The dot that says how a project is, and before it, where there is room, what is wrong or under way. */
function Note({ note, className }: { note: ProjectNote; className?: string }) {
  return (
    <span className={cn('flex shrink-0 items-center gap-2 text-caption', className)}>
      {note.text && <span className={cn('max-sm:hidden', note.tone === 'danger' ? 'text-danger' : note.tone === 'warning' ? 'text-warning' : 'text-fg-muted')}>{note.text}</span>}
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
