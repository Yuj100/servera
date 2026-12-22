import { useQuery } from '@tanstack/react-query'
import { useId, useLayoutEffect, useRef, useState } from 'react'
import { Groups } from '@/components/Pane'
import { ErrorState } from '@/components/ui/EmptyState'
import { Skeleton } from '@/components/ui/Skeleton'
import { Segmented } from '@/components/ui/Tabs'
import { api, errorMessage } from '@/lib/api'
import { cn } from '@/lib/cn'
import { bytes, clockTime, dayTime, px, RANGES } from '@/lib/format'
import { keys, useNodes } from '@/lib/queries'
import { sentence } from '@/lib/sentence'
import type { CanvasService, Volume } from '@/lib/types'
import { inSentence } from '../backups/words'
import { firstIn, nearest, roundSize, tight, usageOf, type Usage } from './usage'

const HOUR = 3_600_000
const DAY = 24 * HOUR
const WORDS = { warning: 'text-warning', danger: 'text-danger' }

/** How full a volume is, how it grew, and the disk it stands on: the space it can grow into. */
export function VolumeUsage({ projectId, envId, node, volume }: { projectId: string; envId: string; node: CanvasService; volume: Volume }) {
  // A week, or for a volume younger than that the shortest range that holds all of its life.
  const [hours, setHours] = useState<(typeof RANGES)[number]['hours']>(() => RANGES.find((r) => Date.now() - Date.parse(volume.createdAt) < r.hours * HOUR)?.hours ?? 168)
  const [chosen, setChosen] = useState(false)
  const range = RANGES.find((r) => r.hours === hours)!
  const series = useQuery({
    queryKey: keys.volumeUsage(projectId, envId, node.service.id, `${hours}h`),
    queryFn: () => api.observability(projectId, envId, 'disk', `${hours}h`, [node.service.id]),
    refetchInterval: 60_000,
  })
  const usage = usageOf(series.data?.times ?? [], series.data?.series.find((s) => s.id === volume.id)?.values ?? [], volume.usedBytes)
  const used = usage.points.at(-1)?.v ?? volume.usedBytes
  const measured = used > 0 || usage.points.length > 0

  const nodes = useNodes(30_000)
  const server = nodes.data?.find((n) => n.id === volume.nodeId)
  const { diskFree: free, diskBytes: total } = (server && 'capacity' in server && server.capacity) || {}
  const known = !!total && free !== undefined
  const full = known ? tight(free, total) : undefined

  return (
    <Groups>
      <h1 className="flex items-center gap-3.5 text-heading leading-tight font-semibold tracking-[-0.025em]">
        <span aria-hidden className={cn('size-3 shrink-0 rounded-full', full === 'danger' ? 'bg-danger' : full ? 'bg-warning' : measured ? 'bg-success' : 'bg-fg-subtle')} />
        <span className="min-w-0 tabular-nums">
          {measured ? `${bytes(used)} used` : 'Not measured yet'}
          {full && <span className={cn('ml-3 text-lead font-normal tracking-normal', WORDS[full])}>{server!.name} is almost full</span>}
        </span>
      </h1>
      {(measured || series.isError) && (
        <section className="pane overflow-hidden" aria-label="Usage over time">
          <Chart
            usage={usage}
            loading={series.isPending}
            error={series.isError && !series.data ? sentence(errorMessage(series.error)) : null}
            onRetry={() => void series.refetch()}
            from={Date.parse(series.data?.times?.[0] ?? '')}
            to={Date.parse(series.data?.times?.at(-1) ?? '')}
            name={range.name}
            made={Date.parse(volume.createdAt)}
          >
            {/* A range of nothing is no choice, but the way back from an empty one is. */}
            {(usage.points.length > 1 || series.isPending || chosen) && (
              <Segmented
                label="Time range"
                value={String(hours)}
                onChange={(v) => {
                  setChosen(true)
                  setHours(Number(v) as typeof hours)
                }}
                options={RANGES.map((r) => ({ value: String(r.hours), label: r.label }))}
              />
            )}
          </Chart>
        </section>
      )}
      {known && <Disk name={measured ? volume.name : undefined} server={server!.name} used={used} free={free} total={total} full={full} />}
    </Groups>
  )
}

const H = 200
const TOP = 26

/** The line of a volume, from nothing to a round size: what is missing in it was not measured. */
function Chart({ usage, loading, error, onRetry, from, to, name, made, children }: { usage: Usage; loading: boolean; error: string | null; onRetry: () => void; from: number; to: number; name: string; made: number; children: React.ReactNode }) {
  const { points, runs, growth } = usage
  const box = useRef<HTMLDivElement>(null)
  const [width, setWidth] = useState(640)
  const [at, setAt] = useState<number | null>(null)
  const says = useId()
  useLayoutEffect(() => {
    const el = box.current
    if (!el) return
    const ro = new ResizeObserver(([e]) => setWidth(e.contentRect.width))
    ro.observe(el)
    return () => ro.disconnect()
  }, [])

  const drawn = points.length > 1
  const long = to - from > 1.1 * DAY
  const time = (t: number) => (long ? dayTime(new Date(t).toISOString()) : clockTime(new Date(t).toISOString(), { seconds: false }))
  const top = roundSize(Math.max(...points.map((p) => p.v), 0))
  const x = (t: number) => (to > from ? ((t - from) / (to - from)) * width : 0)
  const y = (v: number) => H - (v / top) * (H - TOP)
  const line = (run: Usage['points']) => run.map((p, i) => `${i ? 'L' : 'M'}${px(x(p.t))},${px(y(p.v))}`).join(' ')
  const on = drawn && at !== null ? points[at] : undefined
  const first = firstIn(points, from, to, made)
  const since = first === undefined ? undefined : inSentence(new Date(first).toISOString())
  const span = since ? `since ${since}` : `in the ${name.toLowerCase()}`
  const grown = Math.round(growth ?? 0)
  const grew = growth === undefined ? undefined : grown === 0 ? `No change ${span}` : `${grown > 0 ? '+' : '−'}${bytes(Math.abs(grown))} ${span}`

  return (
    <>
      <header className="flex min-h-9 items-center justify-between gap-x-4 gap-y-2 px-5 pt-4 max-sm:flex-col max-sm:items-start">
        <div id={says} className="min-h-[21px] text-body text-fg-muted tabular-nums">
          {on ? (
            <>
              <span className="font-medium text-fg">{bytes(on.v)}</span> {time(on.t)}
            </>
          ) : loading ? (
            <Skeleton className="mt-1 h-3 w-44 animate-appear" />
          ) : (
            (grew ?? (points.length === 1 ? `First measured ${since ?? time(points[0].t)}` : error ? '' : `Not measured in the ${name.toLowerCase()}`))
          )}
        </div>
        {children}
      </header>
      <div
        ref={box}
        className="relative mt-3 touch-pan-y"
        style={{ height: drawn || loading ? H + 32 : undefined }}
        onPointerMove={(e) => {
          if (!drawn) return
          const r = e.currentTarget.getBoundingClientRect()
          setAt(nearest(points, from + ((e.clientX - r.left) / r.width) * (to - from)))
        }}
        onPointerLeave={() => setAt(null)}
      >
        {error ? (
          <div className="px-5 pb-5">
            <ErrorState message={error} onRetry={onRetry} />
          </div>
        ) : loading ? (
          <div role="status" aria-label="Loading" className="absolute inset-x-0 border-y border-border" style={{ top: TOP, height: H - TOP }} />
        ) : drawn ? (
          <>
            <svg width={width} height={H} className="block" role="img" aria-labelledby={says}>
              <line x1={0} x2={width} y1={px(y(top))} y2={px(y(top))} stroke="var(--border)" />
              {runs.map((run) =>
                run.length > 1 ? (
                  <g key={run[0].t}>
                    <path d={`${line(run)} L${px(x(run[run.length - 1].t))},${H} L${px(x(run[0].t))},${H} Z`} fill="currentColor" fillOpacity={0.05} />
                    <path d={line(run)} fill="none" stroke="currentColor" strokeWidth={1.5} strokeLinejoin="round" strokeLinecap="round" />
                  </g>
                ) : (
                  <circle key={run[0].t} cx={px(x(run[0].t))} cy={px(y(run[0].v))} r={1.5} fill="currentColor" />
                ),
              )}
              <line x1={0} x2={width} y1={H - 0.5} y2={H - 0.5} stroke="var(--border)" />
              {on && (
                <>
                  <line x1={px(x(on.t))} x2={px(x(on.t))} y1={TOP} y2={H} stroke="var(--fg-subtle)" />
                  <circle cx={px(x(on.t))} cy={px(y(on.v))} r={4} fill="currentColor" stroke="var(--pane)" strokeWidth={2} />
                </>
              )}
            </svg>
            <span aria-hidden className="absolute right-5 text-micro text-fg-subtle tabular-nums" style={{ top: TOP - 18 }}>
              {bytes(top)}
            </span>
            <p aria-hidden className="flex h-8 items-center justify-between px-5 text-micro text-fg-subtle tabular-nums">
              <span>{time(from)}</span>
              <span>{time(to)}</span>
            </p>
          </>
        ) : (
          <div className="h-2" />
        )}
      </div>
    </>
  )
}

/** The disk of its server: this volume's part of it, whose size the title says, everything else, and what is free. */
function Disk({ name, server, used, free, total, full }: { /** None until it was measured. */ name?: string; server: string; used: number; free: number; total: number; full?: 'warning' | 'danger' }) {
  const rest = Math.max(0, total - free - used)
  const part = (n: number) => `${Math.min(100, (n / total) * 100)}%`
  return (
    <section className="pane px-5 py-4" aria-label={`The disk of ${server}`}>
      <div className="flex flex-wrap items-baseline justify-between gap-x-4 gap-y-0.5 text-body">
        <h2 className="font-medium">The disk of {server}</h2>
        <p className={cn('tabular-nums', full ? WORDS[full] : 'text-fg-muted')}>
          {bytes(free)} free of {bytes(total)}
        </p>
      </div>
      <div aria-hidden className="mt-3 flex h-1.5 gap-px overflow-hidden rounded-full bg-surface-3">
        {/* A few pixels at least: megabytes on a disk of terabytes are still there. */}
        <span className={cn('h-full bg-fg', used > 0 && 'min-w-1')} style={{ width: part(used) }} />
        <span className="h-full bg-fg-subtle/50" style={{ width: part(rest) }} />
      </div>
      <p className="mt-3 flex flex-wrap gap-x-5 gap-y-1 text-caption text-fg-muted tabular-nums">
        {name && <Key className="bg-fg">{name}</Key>}
        <Key className="bg-fg-subtle/50">Everything else {bytes(rest)}</Key>
      </p>
    </section>
  )
}

const Key = ({ className, children }: { className: string; children: React.ReactNode }) => (
  <span className="inline-flex items-center gap-2">
    <span aria-hidden className={cn('size-2 rounded-full', className)} />
    {children}
  </span>
)
