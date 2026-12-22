import { useQuery } from '@tanstack/react-query'
import { useState, type PointerEvent } from 'react'
import { Segmented } from '@/components/ui/Tabs'
import { api } from '@/lib/api'
import { cn } from '@/lib/cn'
import { bytes, clockTime, cores, dayTime, percent, px, RANGES } from '@/lib/format'
import { keys } from '@/lib/queries'
import type { ClusterNode } from '@/lib/types'
import { useFailure } from '@/lib/useFailure'
import { clockMarks, drawn, moments, nearest, pieces, scaleTop, usualStep, type Moment } from './day'
import { MEASURES, usage, type Measure } from './node'

const CHOICES = RANGES.filter((r) => r.hours !== 6).map((r) => ({ value: `${r.hours}h`, label: r.label, hours: r.hours, says: r.name.toLowerCase() }))

const W = 1000
const H = 168
/** Room for the words over the top line. */
const HEAD = 20
const y = (share: number, top: number) => H - 1 - (share / top) * (H - 1 - HEAD)

/** The bytes there are of a measure: none for CPU, or while the server has not said. */
const bytesOf = (n: ClusterNode, measure: Measure) => (measure === 'cpu' ? undefined : measure === 'memory' ? n.capacity?.memoryBytes : n.capacity?.diskBytes)

/** A share of a measure, in its own unit: CPU in percent, memory and disk in bytes. */
function amount(n: ClusterNode, measure: Measure, share: number): string {
  const of = bytesOf(n, measure)
  return of ? bytes(share * of) : percent(share * 100)
}

/** How much it is now, and of how much: "3.4 GB", "of 16 GB". */
function now(n: ClusterNode, measure: Measure, answers: boolean): [string, string] {
  const share = answers ? usage(n)[measure] : undefined
  const of = measure === 'cpu' ? n.capacity?.cpus : bytesOf(n, measure)
  if (!of || share == null) return ['', '']
  const written = measure === 'cpu' ? cores : bytes
  return [written((share / 100) * of).replace(' vCPU', ''), `of ${written(of)}`]
}

/** What it was at a moment: "3.1 GB", "at 14:20". */
const then = (n: ClusterNode, measure: Measure, m: Moment, hours: number): [string, string] => {
  const at = new Date(m.at).toISOString()
  return [amount(n, measure, m.value), hours > 24 ? `on ${dayTime(at)}` : `at ${clockTime(at, { seconds: false })}`]
}

/**
 * How a measure went (experience.md, "Servers"): one line in the text's colour, its points at their
 * time, empty where nothing was measured. Pointing at it says how much it was, and when.
 */
export function DayLine({ node: n, measure, answers }: { node: ClusterNode; measure: Measure; answers: boolean }) {
  const [range, setRange] = useState('24h')
  /** Where it is pointed at, as a share of its width. */
  const [over, setOver] = useState<number | null>(null)
  const { hours, says } = CHOICES.find((c) => c.value === range)!
  const history = useQuery({ queryKey: keys.nodeMetrics(n.id, range), queryFn: () => api.nodeMetrics(n.id, range), refetchInterval: 60_000 })
  const failure = useFailure(history)
  const list = moments(history.data?.points ?? [], measure)
  const step = usualStep(list)
  const read = history.dataUpdatedAt
  const [from, to] = drawn(list, step, read - hours * 3_600_000, read)
  const x = (t: number) => ((t - from) / (to - from)) * W
  const top = scaleTop(list, bytesOf(n, measure))
  const label = MEASURES.find((m) => m.id === measure)!.label
  const peak = list.reduce((m, p) => Math.max(m, p.value), 0)
  const at = over == null ? undefined : nearest(list, from + over * (to - from))
  // A mouse over it, or a finger that presses it or goes along it.
  const point = (e: PointerEvent<SVGSVGElement>) => {
    const r = e.currentTarget.getBoundingClientRect()
    setOver((e.clientX - r.left) / r.width)
  }
  return (
    <div className="px-5 pt-4 pb-4">
      <div className="flex min-h-9 items-center justify-between gap-4">
        <p className="flex min-w-0 gap-x-1 text-body tabular-nums max-sm:flex-wrap max-sm:text-caption max-sm:leading-4">
          {(at ? then(n, measure, at, hours) : now(n, measure, answers)).map((word, i) => (
            <span key={i} className={cn('truncate', i > 0 && 'text-fg-muted')}>
              {word}
            </span>
          ))}
        </p>
        <Segmented label="Time range" value={range} onChange={setRange} options={CHOICES} />
      </div>
      <div className="relative mt-2" style={{ height: H }}>
        <svg
          viewBox={`0 0 ${W} ${H}`}
          preserveAspectRatio="none"
          className="absolute inset-0 size-full touch-pan-y"
          role="img"
          aria-label={list.length ? `${label}, ${says}: up to ${amount(n, measure, peak)}` : `${label}, ${says}: nothing measured`}
          onPointerDown={point}
          onPointerMove={point}
          onPointerLeave={() => setOver(null)}
        >
          {(list.length > 0 || history.isPending ? [1, 0.5, 0] : [0]).map((s) => (
            <line key={s} x1={0} x2={W} y1={y(s, 1)} y2={y(s, 1)} stroke="var(--border)" vectorEffect="non-scaling-stroke" />
          ))}
          <g key={`${measure}${range}${history.isPending}`} className="animate-fade-in">
            {pieces(list, step).map((p) => {
              const line = p.map((m, i) => `${i ? 'L' : 'M'}${px(x(m.at))},${px(y(m.value, top))}`).join(' ')
              return (
                <g key={p[0].at}>
                  <path d={`${line} L${px(x(p[p.length - 1].at))},${H - 1} L${px(x(p[0].at))},${H - 1} Z`} fill="currentColor" fillOpacity={0.05} />
                  <path d={line} fill="none" stroke="currentColor" strokeWidth={1.5} vectorEffect="non-scaling-stroke" strokeLinejoin="round" strokeLinecap="round" />
                </g>
              )
            })}
          </g>
          {at && <line x1={x(at.at)} x2={x(at.at)} y1={HEAD} y2={H} stroke="var(--fg-subtle)" vectorEffect="non-scaling-stroke" />}
        </svg>
        {/* Only the top line has its figure: the line under it is half of that, and a day may run through any words there. */}
        {list.length > 0 ? (
          <span aria-hidden className="pointer-events-none absolute left-0 -translate-y-full pb-0.5 text-micro text-fg-subtle tabular-nums" style={{ top: y(1, 1) }}>
            {amount(n, measure, top)}
          </span>
        ) : (
          (failure || !history.isPending) && (
            <p className="absolute inset-0 flex items-center justify-center text-body text-fg-muted">{failure ? 'Could not be read' : 'Nothing measured yet'}</p>
          )
        )}
      </div>
      <div aria-hidden className="relative mt-2 h-4 text-micro text-fg-subtle tabular-nums">
        {to > 0 &&
          clockMarks(from, to).map((m) => {
            const left = (x(m.at) / W) * 100
            return (
              left > 3 &&
              left < 97 && (
                <span key={m.at} className="absolute -translate-x-1/2 whitespace-nowrap max-sm:even:hidden" style={{ left: `${left}%` }}>
                  {m.label}
                </span>
              )
            )
          })}
      </div>
    </div>
  )
}
