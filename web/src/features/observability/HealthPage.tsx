import { useQueries, useQueryClient, type UseQueryResult } from '@tanstack/react-query'
import { useNavigate } from '@tanstack/react-router'
import { Pencil, Plus, RotateCcw } from 'lucide-react'
import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { flushSync } from 'react-dom'
import { projectHealthRoute } from '@/app/router'
import { Page } from '@/components/Page'
import { Button } from '@/components/ui/Button'
import { EmptyState, PageError } from '@/components/ui/EmptyState'
import { MenuContent, MenuItem, MenuRoot, MenuTrigger } from '@/components/ui/Menu'
import { Skeleton } from '@/components/ui/Skeleton'
import { Segmented } from '@/components/ui/Tabs'
import { cn } from '@/lib/cn'
import { RANGES } from '@/lib/format'
import { useFresh } from '@/lib/motion'
import { isTypingTarget, overlayOpen } from '@/lib/platform'
import { openingEnvironment, useCanvas, useProject } from '@/lib/queries'
import type { CanvasService, DashboardBlock, Project, SeriesResult, UUID } from '@/lib/types'
import { useWorkspace } from '@/lib/workspace'
import { More } from '../logs/Toolbar'
import { ActivityFeed } from '../project/ActivityFeed'
import { Board } from './Board'
import { HEIGHT } from './blocks'
import { COLORS, slotsOf } from './chart'
import { ClockContext, useNewClock } from './clock'
import { inMenu, isMetric, KINDS, nameOf } from './dashboard'
import { Legend } from './Legend'
import { Trouble } from './Trouble'
import { useDashboard } from './useDashboard'
import { useFailures } from './useFailures'
import { drawnOf, seriesQuery, type View } from './view'

/** How an environment does over time (experience.md, "Health"): it draws itself, and is always live. */
export function HealthPage() {
  const { projectId } = projectHealthRoute.useParams()
  const search = projectHealthRoute.useSearch()
  const navigate = useNavigate({ from: projectHealthRoute.fullPath })
  const project = useProject(projectId)
  const environments = project.data?.environments ?? []
  const env = environments.find((e) => e.id === search.env) ?? openingEnvironment(environments)
  const canvas = useCanvas(projectId, env?.id)
  const failed = project.isError ? project : canvas.isError && !canvas.data ? canvas : undefined
  if (failed) {
    return <PageError className="h-full" title={failed === project ? 'This project could not open' : undefined} error={failed.error} onRetry={() => void failed.refetch()} />
  }
  if (!env || !project.data) return null
  const hours = RANGES.find((r) => `${r.hours}h` === search.from)?.hours ?? RANGES[0].hours
  return (
    <Health
      key={env.id}
      project={project.data.project}
      envId={env.id}
      services={canvas.data?.services}
      hours={hours}
      onHours={(h) => void navigate({ search: (prev) => ({ ...prev, from: h === RANGES[0].hours ? undefined : `${h}h` }), replace: true, resetScroll: false })}
    />
  )
}

/** How long the page waits for all of it to come at once before it shows what it has. */
const PATIENCE = 600

function Health({ project, envId, services, hours, onHours }: { project: Project; envId: UUID; services: CanvasService[] | undefined; hours: number; onHours: (h: number) => void }) {
  const projectId = project.id
  const navigate = useNavigate()
  const clock = useNewClock()
  const [chosen, setChosen] = useState<string[]>([])
  const [editing, setEditing] = useState(false)
  const [fresh, setFresh] = useFresh()
  const bar = useRef<HTMLDivElement>(null)
  /** Ends the editing, and gives the focus back to the menu it began in. */
  const stop = useCallback((byKey: boolean) => {
    flushSync(() => setEditing(false))
    bar.current?.querySelector<HTMLElement>('[aria-haspopup=menu]')?.focus({ preventScroll: true, focusVisible: byKey })
  }, [])
  const { workspaces } = useWorkspace()
  const role = workspaces.find((w) => w.id === project.workspaceId)?.role
  const mayEdit = !!role && role !== 'viewer'

  const view = useMemo((): View => {
    const all = services ?? []
    const owner = new Map(all.flatMap((s) => s.volumes.map((v) => [v.id, s.service.id])))
    const slots = slotsOf(
      all.map((s) => s.service.id),
      chosen,
    )
    const serviceOf = (id: string) => owner.get(id) ?? id
    return {
      projectId,
      envId,
      hours,
      names: new Map(all.map((s) => [s.service.id, s.service.name])),
      serviceOf,
      slotOf: (id) => (all.length > 1 ? (slots.get(serviceOf(id)) ?? COLORS) : -1),
      chosen,
    }
  }, [projectId, envId, hours, services, chosen])
  const domains = !!services?.some((s) => s.domains.length > 0)
  const dashboard = useDashboard(projectId, envId, domains)
  const { blocks } = dashboard
  const lines = useLines(view, blocks)
  const trouble = useFailures(view, domains, !!services)

  const known = !!services && !!blocks
  const late = useAfter(PATIENCE, known)
  const [ready, setReady] = useState(false)
  if (!ready && known && (late || (lines.settled && trouble.settled))) setReady(true)

  if (dashboard.error) return <PageError className="h-full" title="The charts could not be read" error={dashboard.error} onRetry={dashboard.retry} />
  if (services?.length === 0) {
    return (
      <EmptyState
        className="h-full"
        title="Nothing runs here yet"
        action={mayEdit && <Button onClick={() => void navigate({ to: '/projects/$projectId', params: { projectId }, search: { env: envId } })}>Add a Service</Button>}
      />
    )
  }

  const wrong = trouble.failures.length + trouble.silent.length > 0
  const names = ready && services && services.length > 1 && (
    <Legend services={services.filter((s) => lines.ids.includes(s.service.id)).map((s) => s.service)} chosen={chosen} onChoose={setChosen} slotOf={view.slotOf} clock={clock} />
  )
  return (
    <ClockContext value={clock}>
      <Page width="wide">
        {editing && blocks ? (
          <EditBar full={blocks.length >= 50} onAdd={(kind) => setFresh(dashboard.add(kind))} onDone={stop} />
        ) : (
          <div ref={bar} className="mb-5 flex min-h-9 items-start justify-between gap-x-6 gap-y-3 max-sm:flex-col-reverse">
            {/* The names stand right above the charts, so under what went wrong. */}
            <div className={cn('flex min-w-0 flex-1 items-center', wrong ? 'max-sm:hidden' : 'min-h-9')}>{!wrong && names}</div>
            <div className="flex shrink-0 items-center gap-2 max-sm:w-full max-sm:justify-between">
              <Segmented label="Range" value={String(hours)} onChange={(h) => onHours(Number(h))} options={RANGES.map((r) => ({ value: String(r.hours), label: r.label }))} />
              {mayEdit && (
                <More>
                  <MenuItem icon={<Pencil />} disabled={!blocks} onSelect={() => setEditing(true)}>
                    Edit
                  </MenuItem>
                  {dashboard.arranged && (
                    <MenuItem icon={<RotateCcw />} onSelect={dashboard.reset}>
                      Default Charts
                    </MenuItem>
                  )}
                </More>
              )}
            </div>
          </div>
        )}
        {!ready || !blocks ? (
          <Waiting />
        ) : (
          <>
            <div inert={editing} className={cn('transition-opacity duration-surface', editing && 'opacity-40')}>
              <Trouble failures={trouble.failures} silent={trouble.silent} view={view}>
                {names && <div className="flex min-h-9 items-center pb-3">{names}</div>}
              </Trouble>
            </div>
            {lines.failed && !editing ? (
              <PageError className="min-h-80" title="The charts could not be read" error={lines.failed} onRetry={lines.retry} />
            ) : (
              <Board blocks={blocks} view={view} dashboard={dashboard} editing={editing} fresh={fresh} />
            )}
            <div inert={editing} className={cn('mt-10 transition-opacity duration-surface', editing && 'opacity-40')}>
              <ActivityFeed projectId={projectId} envId={envId} names={view.names} />
            </div>
          </>
        )}
      </Page>
    </ClockContext>
  )
}

/** What stands above the blocks while they are arranged. */
function EditBar({ full, onAdd, onDone }: { full: boolean; onAdd: (kind: DashboardBlock['kind']) => void; onDone: (byKey: boolean) => void }) {
  const bar = useRef<HTMLDivElement>(null)
  // What was focused, the menu this came from, is gone.
  useEffect(() => bar.current?.focus({ preventScroll: true }), [])
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.key !== 'Escape' || isTypingTarget(e.target) || overlayOpen()) return
      // Escape ends this first, and only then leaves the page.
      e.stopImmediatePropagation()
      onDone(true)
    }
    window.addEventListener('keydown', onKey, { capture: true })
    return () => window.removeEventListener('keydown', onKey, { capture: true })
  }, [onDone])
  return (
    <div ref={bar} role="toolbar" aria-label="Edit" tabIndex={-1} className="mb-5 flex min-h-9 items-center justify-end gap-2 outline-none">
      <MenuRoot>
        <MenuTrigger asChild>
          <Button icon={<Plus className="size-4" />} disabled={full}>
            Add
          </Button>
        </MenuTrigger>
        <MenuContent>
          {KINDS.map((kind) => (
            <MenuItem key={kind} onSelect={() => onAdd(kind)}>
              {inMenu(nameOf({ kind }))}
            </MenuItem>
          ))}
        </MenuContent>
      </MenuRoot>
      <Button variant="primary" onClick={(e) => onDone(e.detail === 0)}>
        Done
      </Button>
    </div>
  )
}

/** The charts on their way, in the places they will stand. */
function Waiting() {
  return (
    <div role="status" aria-label="Loading" className="grid gap-3 animate-appear md:grid-cols-2">
      {[0, 1, 2, 3].map((i) => (
        <div key={i} className="pane">
          <div className="flex h-[50px] items-center px-5 pt-1">
            <Skeleton className="h-3 w-24" />
          </div>
          <div style={{ height: HEIGHT + 16 }} />
        </div>
      ))}
    </div>
  )
}

/** The services that have a line in one of the charts, whether all of these were read, and whether none could be. */
function useLines(view: View, blocks: DashboardBlock[] | undefined) {
  const qc = useQueryClient()
  const charts = useMemo(() => blocks?.flatMap((b) => (isMetric(b.kind) ? [{ metric: b.kind, services: b.services?.length ? b.services : undefined }] : [])) ?? [], [blocks])
  const { hours, serviceOf } = view
  const combine = useCallback(
    (all: Array<UseQueryResult<SeriesResult>>) => ({
      settled: all.every((q) => !q.isPending),
      failed: all.length > 0 && all.every((q) => q.isError && !q.data) ? all[0].error : null,
      ids: [...new Set(all.flatMap((q, i) => (q.data ? drawnOf(q.data, charts[i].metric, hours).series.map((s) => serviceOf(s.id)) : [])))].sort(),
    }),
    [charts, hours, serviceOf],
  )
  const queries = charts.map((c) => seriesQuery(view, c.metric, c.services))
  const now = useQueries({ queries, combine })
  // While another range is read the ones of the last stay.
  const [ids, setIds] = useState(now.ids)
  if (now.settled && ids.join() !== now.ids.join()) setIds(now.ids)
  return { ...now, ids: now.settled ? now.ids : ids, retry: () => queries.forEach((q) => void qc.refetchQueries({ queryKey: q.queryKey })) }
}

/** Whether something has been so for a while. */
function useAfter(ms: number, on: boolean): boolean {
  const [done, setDone] = useState(false)
  useEffect(() => {
    if (!on) return
    const t = setTimeout(() => setDone(true), ms)
    return () => clearTimeout(t)
  }, [on, ms])
  return done
}
