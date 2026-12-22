import { useState, type ReactNode } from 'react'
import { clockTime, dayTime, px } from '@/lib/format'
import { Skeleton } from './Skeleton'
import { hasShape, nearest, stretches, type Reading } from './trendLine'

const W = 300
const H = 56
/** Room under a level of zero, so that the line never runs along the edge of what it stands in. */
const FLOOR = 10

/**
 * A figure and its line (experience.md, "A service"): what it is, how much now, and how it went. The
 * line is drawn in the text's colour, without axes: its shape is the point. Its points stand at their
 * time, and a span nobody measured stays empty; until there is a line to see, the figure stands alone. Pointing at it puts the value and the time under the
 * pointer in the figure's place.
 */
export function Trend({
  label,
  value,
  error,
  times,
  values,
  from,
  to,
  limit,
  format,
}: {
  label: ReactNode
  /** The figure now, or over the range; undefined while it is on its way, null when nobody knows it. */
  value: string | null | undefined
  /** Why there is no figure, shown on hover. */
  error?: string
  times: string[]
  values: number[]
  /** The window the line stands in, in ms since 1970: charts side by side have the same one. */
  from: number
  to: number
  /** The most there can be, in the values' unit: drawn as a hairline, and the scale reaches it. */
  limit?: number
  format: (v: number) => string
}) {
  const [at, setAt] = useState<Reading>()
  const measured = stretches(times, values, from, to)
  const lines = hasShape(measured, from, to) ? measured : []
  const all = lines.flat()
  const peak = Math.max(...all.map((r) => r.value), 0)
  const top = Math.max(limit ?? 0, peak) || 1
  const x = (r: Reading) => px(((r.at - from) / (to - from)) * W)
  const y = (v: number) => px(H - FLOOR - (v / top) * (H - FLOOR - 3))
  const path = (line: Reading[]) => line.map((r, i) => `${i ? 'L' : 'M'}${x(r)},${y(r.value)}`).join(' ')
  // The day too when the range spans more than one.
  const long = to - from > 90_000_000
  const iso = at && new Date(at.at).toISOString()
  return (
    <div className="flex min-w-0 flex-col">
      <p className="truncate text-caption text-fg-muted tabular-nums">{iso ? (long ? dayTime(iso) : clockTime(iso, { seconds: false })) : label}</p>
      <div className="mt-0.5 min-h-[1.25em] truncate text-title leading-tight font-semibold tracking-[-0.02em] tabular-nums" title={value === null ? error : undefined}>
        {at ? format(at.value) : value === undefined ? <Skeleton className="my-1 h-[17px] w-14 animate-appear" /> : (value ?? '—')}
      </div>
      <svg
        viewBox={`0 0 ${W} ${H}`}
        preserveAspectRatio="none"
        className="mt-3 h-14 w-full"
        role="img"
        aria-label={typeof label === 'string' ? `${label}, ${all.length ? `up to ${format(peak)}` : 'nothing measured yet'}` : undefined}
        onPointerMove={(e) => {
          const r = e.currentTarget.getBoundingClientRect()
          setAt(nearest(all, from + ((e.clientX - r.left) / r.width) * (to - from)))
        }}
        onPointerLeave={() => setAt(undefined)}
      >
        {all.length > 0 && limit !== undefined && <line x1={0} x2={W} y1={y(limit)} y2={y(limit)} stroke="var(--border-strong)" vectorEffect="non-scaling-stroke" />}
        {lines.map((line) =>
          line.length > 1 ? (
            <g key={line[0].at}>
              <path d={`${path(line)} L${x(line[line.length - 1])},${H} L${x(line[0])},${H} Z`} fill="currentColor" fillOpacity={0.05} />
              <path d={path(line)} fill="none" stroke="currentColor" strokeWidth={1.5} vectorEffect="non-scaling-stroke" strokeLinejoin="round" strokeLinecap="round" />
            </g>
          ) : (
            <path key={line[0].at} d={`${path(line)} l0,0`} stroke="currentColor" strokeWidth={4} vectorEffect="non-scaling-stroke" strokeLinecap="round" />
          ),
        )}
        {at && <line x1={x(at)} x2={x(at)} y1={0} y2={H} stroke="var(--fg-subtle)" vectorEffect="non-scaling-stroke" />}
      </svg>
    </div>
  )
}
