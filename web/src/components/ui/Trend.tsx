import { useState, type ReactNode } from 'react'
import { cn } from '@/lib/cn'
import { clockTime, dayTime, px } from '@/lib/format'

const W = 300
const H = 56
/** Room under a level of zero, so that the line never runs along the edge of what it stands in. */
const FLOOR = 10

/**
 * A figure and its line (experience.md, "A service"): what it is, how much now, and how it went. The
 * line is drawn in the text's colour, without axes: its shape is the point. Pointing at it puts the
 * value and the time under the pointer in the figure's place.
 */
export function Trend({
  label,
  value,
  times,
  values,
  limit,
  format,
  className,
}: {
  label: ReactNode
  /** The figure now, or over the range. */
  value: string
  times: string[]
  values: number[]
  /** The most there can be, in the values' unit: drawn as a hairline, and the scale reaches it. */
  limit?: number
  format: (v: number) => string
  className?: string
}) {
  const [at, setAt] = useState<number | null>(null)
  const measured = values.length > 1
  // One value, or none yet, is a level line: the figure never stands above an empty hole.
  const series = measured ? values : [values[0] ?? 0, values[0] ?? 0]
  const peak = Math.max(...series, 0)
  const top = Math.max(limit ?? 0, measured ? peak : peak * 2) || 1
  const step = W / (series.length - 1)
  const y = (v: number) => H - FLOOR - (v / top) * (H - FLOOR - 3)
  const line = series.map((v, i) => `${i ? 'L' : 'M'}${px(i * step)},${px(y(v))}`).join(' ')
  const hover = measured && at !== null && values[at] !== undefined
  // The day too when the range spans more than one.
  const long = times.length > 1 && new Date(times[times.length - 1]).getTime() - new Date(times[0]).getTime() > 90_000_000
  return (
    <div className={cn('flex min-w-0 flex-col', className)}>
      <p className="truncate text-caption text-fg-muted tabular-nums">{hover ? (long ? dayTime(times[at]) : clockTime(times[at], { seconds: false })) : label}</p>
      <p className="mt-0.5 truncate text-title leading-tight font-semibold tracking-[-0.02em] tabular-nums">{hover ? format(values[at]) : value}</p>
      <svg
        viewBox={`0 0 ${W} ${H}`}
        preserveAspectRatio="none"
        className="mt-3 h-14 w-full"
        role="img"
        aria-label={typeof label === 'string' ? `${label}, ${measured ? `up to ${format(peak)}` : 'nothing measured yet'}` : undefined}
        onPointerMove={(e) => {
          if (!measured) return
          const r = e.currentTarget.getBoundingClientRect()
          setAt(Math.max(0, Math.min(values.length - 1, Math.round(((e.clientX - r.left) / r.width) * (values.length - 1)))))
        }}
        onPointerLeave={() => setAt(null)}
      >
        <path d={`${line} L${W},${H} L0,${H} Z`} fill="currentColor" fillOpacity={0.05} />
        {limit !== undefined && <line x1={0} x2={W} y1={y(limit)} y2={y(limit)} stroke="var(--border-strong)" vectorEffect="non-scaling-stroke" />}
        <path d={line} fill="none" stroke="currentColor" strokeWidth={1.5} vectorEffect="non-scaling-stroke" strokeLinejoin="round" strokeLinecap="round" />
        {hover && <line x1={at * step} x2={at * step} y1={0} y2={H} stroke="var(--fg-subtle)" vectorEffect="non-scaling-stroke" />}
      </svg>
    </div>
  )
}
