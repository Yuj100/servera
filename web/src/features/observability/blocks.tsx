import { keepPreviousData, useQuery } from '@tanstack/react-query'
import { Link, type LinkProps } from '@tanstack/react-router'
import { ChevronRight } from 'lucide-react'
import { useMemo, useState, type CSSProperties, type ReactNode } from 'react'
import { Button } from '@/components/ui/Button'
import { Skeleton } from '@/components/ui/Skeleton'
import { api } from '@/lib/api'
import { whyUnread } from '@/lib/away'
import { cn } from '@/lib/cn'
import { bytes, count, percent, short } from '@/lib/format'
import { keys } from '@/lib/queries'
import type { DashboardBlock, ObsMetric } from '@/lib/types'
import { useAgain } from '@/lib/useAgain'
import { useFailure } from '@/lib/useFailure'
import { LineRow } from '../logs/Lines'
import { type Column, type Line, lineOf, markOf } from '../logs/line'
import { COLUMNS, requestLine } from '../logs/request'
import { perStep, stepMs } from './chart'
import { isMetric, titleOf } from './dashboard'
import { METRICS } from './metrics'
import { TimeChart } from './TimeChart'
import { drawnOf, every, seriesQuery, type View } from './view'

/** The height of what a block shows. */
export const HEIGHT = 212
/** As many lines as stand in the height of a chart. */
const LINES = 9

/** One block of Health: its name, and what it shows, which rests while the blocks are arranged. */
export function Block({ block, view, editing, menu }: { block: DashboardBlock; view: View; editing: boolean; menu: ReactNode }) {
  const metric = isMetric(block.kind) ? block.kind : undefined
  return (
    <>
      <header className={cn('flex items-start gap-3 px-5 pt-4 pb-3', editing && 'touch-none')}>
        <div className="min-w-0 flex-1">
          <h2 className="flex min-w-0 items-center text-body font-medium">
            <Name block={block} view={view} still={editing} />
            {metric && (METRICS[metric].summed ? <Per metric={metric} services={block.services} view={view} /> : <Aside>{METRICS[metric].aside}</Aside>)}
            {block.kind === 'usage' && <Online view={view} />}
          </h2>
          {block.description && <p className="mt-0.5 text-caption text-fg-muted">{block.description}</p>}
        </div>
        {menu}
      </header>
      <div inert={editing} className="flex min-w-0 flex-1 flex-col">
        {metric ? (
          <MetricBody metric={metric} services={block.services} title={titleOf(block)} view={view} />
        ) : block.kind === 'usage' ? (
          <UsageBody view={view} />
        ) : block.kind === 'logs' ? (
          <LogsBody block={block} view={view} />
        ) : (
          <RequestsBody block={block} view={view} />
        )}
      </div>
    </>
  )
}

/** Its name; lines from a log lead there. */
function Name({ block, view, still }: { block: DashboardBlock; view: View; still: boolean }) {
  const title = <span className="truncate">{titleOf(block)}</span>
  if (block.kind !== 'logs' || still) return title
  return (
    <Link to="/projects/$projectId/logs" params={{ projectId: view.projectId }} search={logsAt(block, view)} className="flex min-w-0 items-center gap-0.5 rounded-xs">
      {title}
      <ChevronRight aria-hidden className="size-4 shrink-0 text-fg-subtle" />
    </Link>
  )
}

/** What a name leaves open, quieter beside it. */
const Aside = ({ children }: { children: ReactNode }) => children && <span className="ml-2 shrink-0 font-normal text-fg-muted">{children}</span>

/** Over how long each value of a count is counted: a longer range has longer steps. */
function Per({ metric, services, view }: { metric: ObsMetric; services?: string[]; view: View }) {
  const { data } = useSeries(view, metric, services)
  return <Aside>{data && perStep(stepMs(data.step))}</Aside>
}

/** What a block shows could not be read. */
function Silent({ error, onRetry }: { error: unknown; onRetry: () => unknown }) {
  const [trying, again] = useAgain(onRetry)
  return (
    <div role="alert" className="flex flex-1 flex-col items-center justify-center gap-3 px-5 pb-5 text-caption text-fg-muted" style={{ minHeight: HEIGHT }}>
      {whyUnread(error)}
      <Button size="sm" loading={trying} onClick={again}>
        Try Again
      </Button>
    </div>
  )
}

const useSeries = (view: View, metric: ObsMetric, services?: string[]) =>
  useQuery({ ...seriesQuery(view, metric, services?.length ? services : undefined), refetchInterval: every(view.hours), placeholderData: keepPreviousData })

function MetricBody({ metric, services, title, view }: { metric: ObsMetric; services?: string[]; title: string; view: View }) {
  const m = METRICS[metric]
  const { hours, slotOf, serviceOf, chosen } = view
  const q = useSeries(view, metric, services)
  const failure = useFailure(q)
  // Until a new range has come the picture of the old one stays, over the time it covers.
  const [covers, setCovers] = useState(hours)
  if (!q.isPlaceholderData && covers !== hours) setCovers(hours)
  const drawn = useMemo(() => {
    if (!q.data) return undefined
    const { series, ...d } = drawnOf(q.data, metric, covers)
    const shown = series.flatMap((s) => {
      const of = serviceOf(s.id)
      return chosen.length && !chosen.includes(of) ? [] : [{ ...s, of, slot: slotOf(s.id) }]
    })
    return { ...d, series: shown }
  }, [q.data, metric, covers, slotOf, serviceOf, chosen])
  if (failure) return <Silent error={failure} onRetry={q.refetch} />
  return (
    <TimeChart
      label={title}
      times={drawn?.times ?? none}
      span={drawn?.span}
      step={drawn?.step}
      series={drawn?.series ?? none}
      unit={m.unit}
      format={m.format}
      height={HEIGHT}
      legend={false}
      empty={drawn ? m.empty : ''}
      note={m.http && covers > 24 ? 'Kept for 24 hours' : undefined}
      className={cn('px-5 pb-4 transition-opacity', q.isPlaceholderData && 'opacity-40 delay-200')}
    />
  )
}

const none: never[] = []

const useUsage = (view: View) =>
  useQuery({
    queryKey: keys.observabilityUsage(view.projectId, view.envId, `${view.hours}h`),
    queryFn: () => api.environmentUsage(view.projectId, view.envId, `${view.hours}h`),
    refetchInterval: every(view.hours),
    placeholderData: keepPreviousData,
  })

function Online({ view }: { view: View }) {
  const { data: u } = useUsage(view)
  return <Aside>{u && `${count(u.running)} of ${count(u.services)} online`}</Aside>
}

/** What the environment uses now, and moved in the range. */
function UsageBody({ view }: { view: View }) {
  const q = useUsage(view)
  const failure = useFailure(q)
  const u = q.data
  if (failure) return <Silent error={failure} onRetry={q.refetch} />
  const figures: Array<[string, string | undefined]> = [
    ['CPU', u && percent(u.cpu * 100)],
    ['Memory', u && bytes(u.memoryBytes)],
    ['Volumes', u && bytes(u.diskBytes)],
    ['Requests', u && short(u.requests)],
    ['Failed', u && (u.requests ? percent(u.errors) : '—')],
    ['Data sent', u && bytes(u.egressBytes)],
  ]
  return (
    <div className="@container flex flex-1 flex-col" style={{ minHeight: HEIGHT }}>
      <dl className={cn('grid flex-1 grid-cols-2 content-evenly gap-x-4 px-5 pb-4 transition-opacity @md:grid-cols-3', q.isPlaceholderData && 'opacity-40 delay-200')}>
        {figures.map(([name, value]) => (
          <div key={name} className="min-w-0">
            <dt className="truncate text-caption text-fg-muted">{name}</dt>
            <dd className="truncate text-heading font-semibold tabular-nums">{value ?? <Skeleton className="my-3 h-3.5 w-16 animate-appear" />}</dd>
          </div>
        ))}
      </dl>
    </div>
  )
}

/** What a block of lines looks for in the logs. */
const searchOf = (b: DashboardBlock) => [b.errorsOnly ? '@level:error' : '', b.query ?? ''].filter(Boolean).join(' ')

/** The same lines in Logs. A block for some services asks for them by name. */
function logsAt(block: DashboardBlock, view: View) {
  const names = (block.services ?? []).flatMap((id) => view.names.get(id) ?? [])
  const words = searchOf(block)
  // OR binds less than the rest, so each service brings the whole search with it.
  const q = names.length ? names.map((n) => [`@service:${/\s/.test(n) ? `"${n}"` : n}`, words].filter(Boolean).join(' ')).join(' OR ') : words
  return { env: view.envId, q: q || undefined, from: `${view.hours}h` }
}

/** The newest lines of the environment's services, or of some of them. */
function LogsBody({ block, view }: { block: DashboardBlock; view: View }) {
  const only = block.services?.length ? block.services : undefined
  const search = searchOf(block)
  const range = `${view.hours}h`
  const q = useQuery({
    queryKey: keys.observabilityLogs(view.projectId, view.envId, only, search, range),
    queryFn: () => api.logs(view.projectId, view.envId, { q: search, from: range, services: only, limit: LINES }),
    refetchInterval: every(view.hours),
    placeholderData: keepPreviousData,
  })
  const several = (only?.length ?? view.names.size) > 1
  const at = logsAt(block, view)
  return (
    <LinesBody
      q={q}
      lines={q.data?.entries.map((e) => ({ ...lineOf(e), ...(block.errorsOnly && { error: false }) }))}
      columns={several ? [serviceOf(q.data?.entries)] : none}
      empty={block.errorsOnly && !block.query ? 'No errors' : 'Nothing written'}
      to={(l) => ({ to: '/projects/$projectId/logs', params: { projectId: view.projectId }, search: { ...at, log: Number(l.key) } })}
    />
  )
}

/** The newest requests through the services' domains. */
function RequestsBody({ block, view }: { block: DashboardBlock; view: View }) {
  const only = block.services?.length ? block.services : undefined
  const range = `${view.hours}h`
  const q = useQuery({
    queryKey: keys.observabilityHTTPLogs(view.projectId, view.envId, only, block.status, range),
    queryFn: () => api.observabilityHTTPLogs(view.projectId, view.envId, { services: only, status: block.status, since: range, limit: LINES }),
    refetchInterval: every(view.hours),
    placeholderData: keepPreviousData,
  })
  const several = (only?.length ?? view.names.size) > 1
  const rows = useMemo(() => [...(q.data?.entries ?? [])].reverse().map((e, i) => ({ ...e, key: `${e.ts} ${i}` })), [q.data])
  const serviceAt = new Map(rows.map((r) => [r.key, r.serviceId]))
  return (
    <LinesBody
      q={q}
      lines={
        q.data &&
        rows.map((r) => {
          const line = requestLine(r)
          return { ...line, cells: { ...line.cells, service: r.service }, ...(block.status === '5xx' && { error: false }) }
        })
      }
      columns={several ? [serviceOf(rows), ...COLUMNS] : COLUMNS}
      empty="No requests"
      to={(l) => ({
        to: '/projects/$projectId',
        params: { projectId: view.projectId },
        search: { env: view.envId, service: serviceAt.get(l.key), tab: 'logs', target: block.status === '5xx' ? '5xx' : 'http' },
      })}
    />
  )
}

/** The column of the services' names, no wider than the ones that stand there. */
const serviceOf = (rows: Array<{ service: string }> = []): Column => ({ id: 'service', width: `${Math.min(14, Math.max(3, ...rows.map((r) => r.service.length)))}ch` })

/**
 * The end of a log, as it looks in Logs: a line leads to its place there. A block of errors only has
 * no red bars, which would say of every line what its name says.
 */
function LinesBody({
  q,
  lines,
  columns,
  empty,
  to,
}: {
  q: { data: unknown; error: unknown; isPlaceholderData: boolean; refetch: () => unknown }
  lines: Line[] | undefined
  columns: Column[]
  empty: string
  to: (l: Line) => LinkProps
}) {
  const failure = useFailure(q)
  if (failure) return <Silent error={failure} onRetry={q.refetch} />
  const template = ['8ch', ...columns.map((c) => c.width), 'minmax(0,1fr)'].join(' ')
  let mark = 0
  return (
    <div
      style={{ '--cols': template, minHeight: HEIGHT } as CSSProperties}
      className={cn('flex flex-1 flex-col pb-3 font-mono text-caption leading-5 transition-opacity [--side:20px]', q.isPlaceholderData && 'opacity-40 delay-200')}
    >
      {lines?.length === 0 && <p className="flex flex-1 items-center justify-center pb-4 font-sans text-caption text-fg-subtle">{empty}</p>}
      {lines?.map((l, i) => {
        mark = markOf(l, lines[i - 1], mark)
        return (
          <Link key={l.key} {...to(l)} className="block transition-colors hover:bg-surface-2/70 focus-visible:-outline-offset-2">
            <LineRow line={l} mark={mark} selected={false} pressable={false} columns={columns} wrap={false} brief={false} fields words={none} />
          </Link>
        )
      })}
    </div>
  )
}
