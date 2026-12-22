import { memo, useEffect, useId, useLayoutEffect, useMemo, useRef, useState, type KeyboardEvent, type PointerEvent } from 'react'
import { cn } from '@/lib/cn'
import { px } from '@/lib/format'
import { roundName, roundTimes } from '../logs/range'
import { type Axis, axisOf, COLORS, nearest, runs, seriesColor, stepAt, stepName, type Unit } from './chart'
import { useClock, usePointed } from './clock'

export interface ChartSeries {
  id: string
  name: string
  /** Its place among the series colours, the same wherever it is drawn. */
  slot: number
  /** What it belongs to, when the page knows it by something else: a volume by its service. */
  of?: string
  values: Array<number | null>
}

/** Above the plot, so that the top label has room; under it, where the clock stands; and before it, for the labels. */
const HEAD = 8
const FOOT = 26
const GUTTER = 52
/** How near a line someone points, in pixels, to mean that line. */
const NEAR = 26
/** The most values that are said at once. */
const SAID = 10

const ownerOf = (s: ChartSeries) => s.of ?? s.id
/** A grey line that is pointed at stands out from the other grey ones. */
const colorOf = (s: ChartSeries, lit: string | null) => (s.slot >= COLORS && lit === ownerOf(s) ? 'var(--fg)' : seriesColor(s.slot))

/**
 * Lines over time (experience.md, "Health"): each point at its time, straight lines between them, and
 * nothing where nothing was measured. The axis begins at zero and steps by round numbers. Pointing at
 * it, sliding a finger over it or moving through it with the arrow keys says every value of that
 * moment, highest first, and marks the moment in the page's other charts.
 */
export function TimeChart({
  label = 'Chart',
  times,
  series,
  format,
  unit,
  step = 60_000,
  span,
  height = 220,
  integer = false,
  legend = true,
  empty = 'Nothing measured in this range',
  note,
  className,
}: {
  label?: string
  times: string[]
  series: ChartSeries[]
  /** A value as it is said: "65 MB". */
  format: (v: number) => string
  /** What the axis counts. Without it the labels are the values as they are said. */
  unit?: Unit
  /** How long one value covers, in milliseconds. */
  step?: number
  /** From when to when it reaches, when that is more than what was measured. */
  span?: [number, number]
  height?: number
  /** Counts: the axis steps by whole numbers. */
  integer?: boolean
  /** Names its lines below it. Off where the page does. */
  legend?: boolean
  /** Said when there is nothing to draw. */
  empty?: string
  /** Said in the part before the first measured moment, when that is empty by design. */
  note?: string
  className?: string
}) {
  const id = useId()
  const clock = useClock()
  const pointed = usePointed(clock)
  const box = useRef<HTMLDivElement>(null)
  const width = useWidth(box)
  const at = useMemo(() => times.map((t) => Date.parse(t)), [times])
  const from = span?.[0] ?? at[0] ?? 0
  const until = span?.[1] ?? at.at(-1) ?? 0
  const drawn = series.some((s) => s.values.some((v) => v != null))
  const axis = useMemo(() => {
    const max = series.reduce((m, s) => s.values.reduce<number>((n, v) => (v != null && v > n ? v : n), m), 0)
    const a = axisOf(max, unit ?? (integer ? 'count' : 'percent'))
    return unit ? a : { ...a, ticks: a.ticks.map((t) => ({ ...t, label: format(t.at) })) }
  }, [series, unit, integer, format])

  const W = Math.max(0, width - GUTTER)
  const H = height - HEAD - FOOT
  const x = (t: number) => GUTTER + (until > from ? (t - from) / (until - from) : 1) * W
  const y = (v: number) => HEAD + H - (v / axis.top) * H
  const measured = (i: number) => series.some((s) => s.values[i] != null)

  // What was pointed at with a finger stays until another place is touched.
  useEffect(() => {
    const away = (e: globalThis.PointerEvent) => {
      if (!(e.target as Element | null)?.closest?.('[data-chart]')) clock.clear()
    }
    document.addEventListener('pointerdown', away)
    return () => document.removeEventListener('pointerdown', away)
  }, [clock])

  const here = pointed.chart === id
  // A line that is not drawn here leaves these as they are.
  const lit = pointed.line && series.some((s) => ownerOf(s) === pointed.line) ? pointed.line : null
  const place = pointed.at === null ? -1 : here ? at.indexOf(pointed.at) : (stepAt(at, pointed.at, step) ?? -1)
  const i = place < 0 || !drawn ? null : place

  const onPointer = (e: PointerEvent) => {
    if (!width || !drawn) return
    const r = box.current!.getBoundingClientRect()
    const t = from + ((e.clientX - r.left - GUTTER) / W) * (until - from)
    const next = nearest(at, t, measured)
    // Far from anything measured there is nothing to say.
    if (next === null || Math.abs(x(at[next]) - x(t)) > Math.max(24, W / Math.max(1, at.length - 1))) return clock.clear()
    let line: string | null = null
    let off = NEAR
    for (const s of series) {
      const v = s.values[next]
      const d = v == null ? NEAR : Math.abs(y(v) - (e.clientY - r.top))
      if (d < off) [line, off] = [ownerOf(s), d]
    }
    clock.point({ at: at[next], chart: id, line: series.length > 1 ? line : null })
  }

  const onKeyDown = (e: KeyboardEvent) => {
    if (e.metaKey || e.ctrlKey || e.altKey || !drawn) return
    const known = at.flatMap((_, k) => (measured(k) ? [k] : []))
    const now = here && i !== null ? known.indexOf(i) : known.length
    const to = { ArrowLeft: now - 1, ArrowRight: now + 1, PageUp: now - 10, PageDown: now + 10, Home: 0, End: known.length - 1 }[e.key]
    if (to !== undefined) {
      e.preventDefault()
      clock.point({ at: at[known[Math.max(0, Math.min(known.length - 1, to))]], chart: id })
    } else if (e.key === 'Escape' && here) {
      e.preventDefault()
      e.stopPropagation()
      clock.clear()
    } else if ((e.key === 'ArrowUp' || e.key === 'ArrowDown') && here && i !== null && series.length > 1) {
      e.preventDefault()
      const order = said(series, i).map(ownerOf)
      const next = order.indexOf(pointed.line ?? '') + (e.key === 'ArrowDown' ? 1 : -1)
      clock.point({ line: order[(next + order.length) % order.length] })
    }
  }

  const values = here && i !== null ? said(series, i) : []
  // One line alone needs its name only where others stand beside this chart.
  const named = series.length > 1 || (!legend && series[0]?.slot >= 0)
  const last = Math.max(0, at.length - 1)
  return (
    <div className={cn('flex min-w-0 flex-col gap-3', className)}>
      <div
        ref={box}
        data-chart
        role="slider"
        aria-label={label}
        aria-orientation="horizontal"
        aria-valuemin={0}
        aria-valuemax={last}
        aria-valuenow={i ?? last}
        aria-valuetext={values.length ? `${stepName(at[i!], step)}: ${values.map((s) => (named ? `${s.name} ` : '') + format(s.value)).join(', ')}` : drawn ? 'Not pointed at' : empty}
        tabIndex={drawn ? 0 : -1}
        onPointerDown={onPointer}
        onPointerMove={onPointer}
        onPointerLeave={(e) => e.pointerType === 'mouse' && clock.clear()}
        onKeyDown={onKeyDown}
        onBlur={() => clock.now().chart === id && clock.clear()}
        className="relative touch-pan-y rounded-xs outline-offset-4 select-none"
        style={{ height }}
      >
        {width > 0 && (
          <>
            <svg width={width} height={height} aria-hidden className="block overflow-visible">
              <Grid axis={axis} width={width} height={height} from={from} until={until} bare={!drawn} />
              {drawn && (
                <g className="animate-fade-in">
                  <Plot series={series} at={at} from={from} until={until} top={axis.top} width={width} height={height} lit={lit} />
                </g>
              )}
              {i !== null && (
                <g>
                  <line x1={Math.round(x(at[i]))} x2={Math.round(x(at[i]))} y1={HEAD} y2={HEAD + H} stroke="var(--fg-subtle)" strokeOpacity={0.5} />
                  {series.map((s) => {
                    const v = s.values[i]
                    return (
                      v != null && (
                        <circle
                          key={s.id}
                          cx={px(x(at[i]))}
                          cy={px(y(v))}
                          r={3.5}
                          fill={colorOf(s, lit)}
                          stroke="var(--pane)"
                          strokeWidth={1.5}
                          opacity={lit && lit !== ownerOf(s) ? 0.2 : 1}
                        />
                      )
                    )
                  })}
                </g>
              )}
            </svg>
            {!drawn && (
              <p className="pointer-events-none absolute inset-x-0 flex items-center justify-center text-caption text-fg-subtle" style={{ top: HEAD, height: H }}>
                {empty}
              </p>
            )}
            {note && drawn && x(at[0]) - GUTTER > 160 && (
              <p className="pointer-events-none absolute flex items-center justify-center text-caption text-fg-subtle" style={{ top: HEAD, height: H, left: GUTTER, width: x(at[0]) - GUTTER }}>
                {note}
              </p>
            )}
            {values.length > 0 && <Said at={x(at[i!])} width={width} title={stepName(at[i!], step)} values={values} format={format} lit={lit} named={named} />}
          </>
        )}
      </div>
      {drawn && <Figures label={label} series={series} format={format} />}
      {legend && series.length > 1 && (
        <ul className="flex flex-wrap gap-x-4 gap-y-1 text-caption text-fg-muted" aria-label="Legend">
          {series.map((s) => (
            <li key={s.id} className="flex items-center gap-2" onPointerEnter={() => clock.point({ line: ownerOf(s) })} onPointerLeave={() => clock.point({ line: null })}>
              <Key slot={s.slot} />
              {s.name}
            </li>
          ))}
        </ul>
      )}
    </div>
  )
}

/** The bit of a line that stands before its name. */
export function Key({ slot, className }: { slot: number; className?: string }) {
  return <span aria-hidden className={cn('h-0.5 w-3 shrink-0 rounded-full', className)} style={{ background: seriesColor(slot) }} />
}

type SaidSeries = ChartSeries & { value: number }

/** The values of one step, highest first. */
function said(series: ChartSeries[], i: number): SaidSeries[] {
  return series.flatMap((s) => (s.values[i] == null ? [] : [{ ...s, value: s.values[i]! }])).sort((a, b) => b.value - a.value)
}

/** The width of an element, known before it is drawn and followed as it changes. */
function useWidth(ref: React.RefObject<HTMLElement | null>): number {
  const [width, setWidth] = useState(0)
  useLayoutEffect(() => {
    const el = ref.current
    if (!el) return
    const measure = () => setWidth(el.clientWidth)
    measure()
    const resized = new ResizeObserver(measure)
    resized.observe(el)
    return () => resized.disconnect()
  }, [ref])
  return width
}

const Grid = memo(function Grid({ axis, width, height, from, until, bare }: { axis: Axis; width: number; height: number; from: number; until: number; bare: boolean }) {
  const [W, H] = [width - GUTTER, height - HEAD - FOOT]
  const clock = until > from ? roundTimes(from, until, Math.max(2, Math.floor(W / 84))) : { at: [], step: 0 }
  return (
    <g className="fill-fg-subtle text-micro tabular-nums">
      {(bare ? axis.ticks.slice(0, 1) : axis.ticks).map((t) => {
        // On a whole pixel, so that a hairline is one.
        const y = Math.round(HEAD + H - (t.at / axis.top) * H) + 0.5
        return (
          <g key={t.at}>
            <line x1={GUTTER} x2={width} y1={y} y2={y} stroke={t.at ? 'var(--border)' : 'var(--border-strong)'} />
            {!bare && (
              <text x={0} y={y} dy="0.33em">
                {t.label}
              </text>
            )}
          </g>
        )
      })}
      {clock.at.map((t) => {
        const name = roundName(t, clock.step)
        // The last one stands at the end of the axis rather than over it.
        const x = Math.min(GUTTER + ((t - from) / (until - from)) * W, width - name.length * 3.3)
        return (
          <text key={t} x={px(x)} y={height - 5} textAnchor="middle">
            {name}
          </text>
        )
      })}
    </g>
  )
})

const Plot = memo(function Plot({
  series,
  at,
  from,
  until,
  top,
  width,
  height,
  lit,
}: {
  series: ChartSeries[]
  at: number[]
  from: number
  until: number
  top: number
  width: number
  height: number
  lit: string | null
}) {
  const [W, H] = [width - GUTTER, height - HEAD - FOOT]
  const x = (i: number) => px(GUTTER + (until > from ? (at[i] - from) / (until - from) : 1) * W)
  const y = (v: number) => px(HEAD + H - (v / top) * H)
  // The grey ones are the ground the coloured ones stand on.
  const ordered = [...series.filter((s) => s.slot >= COLORS), ...series.filter((s) => s.slot < COLORS)]
  return ordered.map((s) => {
    const color = colorOf(s, lit)
    const parts = runs(s.values)
    const path = ([a, b]: [number, number]) => {
      let d = ''
      for (let i = a; i <= b; i++) d += `${i === a ? 'M' : 'L'}${x(i)},${y(s.values[i]!)}`
      return d
    }
    const long = parts.filter(([a, b]) => b > a)
    return (
      <g key={s.id} className="transition-opacity" opacity={lit && lit !== ownerOf(s) ? 0.2 : 1}>
        {/* A line alone has a ground under it, as on a service's Overview. */}
        {series.length === 1 && <path d={long.map((r) => `${path(r)}L${x(r[1])},${HEAD + H}L${x(r[0])},${HEAD + H}Z`).join('')} fill={color} fillOpacity={0.06} />}
        <path d={long.map(path).join('')} fill="none" stroke={color} strokeWidth={s.slot < COLORS || lit === ownerOf(s) ? 1.5 : 1} strokeLinejoin="round" strokeLinecap="round" />
        {parts.map(([a, b]) => a === b && <circle key={a} cx={x(a)} cy={y(s.values[a]!)} r={2} fill={color} />)}
      </g>
    )
  })
})

/** Every value of the moment pointed at. It stands on the side with more room and never moves the page. */
function Said({
  at,
  width,
  title,
  values,
  format,
  lit,
  named,
}: {
  at: number
  width: number
  title: string
  values: SaidSeries[]
  format: (v: number) => string
  lit: string | null
  named: boolean
}) {
  const left = at > width / 2
  let rows = values
  if (values.length > SAID) {
    rows = values.slice(0, SAID - 1)
    // The one that is pointed at is said even when many are higher.
    const one = values.find((v) => ownerOf(v) === lit)
    if (one && !rows.includes(one)) rows = [...rows.slice(0, -1), one]
  }
  return (
    <div
      aria-hidden
      className="pointer-events-none absolute top-0 z-10 min-w-36 rounded-control bg-material px-3.5 py-2.5 text-caption shadow-float backdrop-blur-xl backdrop-saturate-150"
      style={{ ...(left ? { right: width - at + 12 } : { left: at + 12 }), maxWidth: Math.max(at, width - at) }}
    >
      <p className="mb-1 whitespace-nowrap text-fg-muted tabular-nums">{title}</p>
      {rows.map((s) => (
        <p key={s.id} className={cn('flex items-center gap-2 leading-5', lit && lit !== ownerOf(s) && 'text-fg-muted')}>
          {named && <Key slot={s.slot} />}
          {named && <span className="min-w-0 flex-1 truncate">{s.name}</span>}
          <span className={cn('font-medium whitespace-nowrap tabular-nums', named && 'pl-3')}>{format(s.value)}</span>
        </p>
      ))}
      {rows.length < values.length && <p className="leading-5 text-fg-muted">{values.length - rows.length} more</p>}
    </div>
  )
}

/** The chart for who does not see it: each line's last, lowest and highest value. */
const Figures = memo(function Figures({ label, series, format }: { label: string; series: ChartSeries[]; format: (v: number) => string }) {
  return (
    // Around the table, which is as wide as its words whatever width it is given.
    <div className="sr-only">
      <table>
        <caption>{label}</caption>
        <thead>
          <tr>
            <th scope="col">Name</th>
            <th scope="col">Now</th>
            <th scope="col">Lowest</th>
            <th scope="col">Highest</th>
          </tr>
        </thead>
        <tbody>
          {series.map((s) => {
            const all = s.values.filter((v) => v != null)
            return (
              all.length > 0 && (
                <tr key={s.id}>
                  <th scope="row">{s.name}</th>
                  <td>{format(all[all.length - 1])}</td>
                  <td>{format(Math.min(...all))}</td>
                  <td>{format(Math.max(...all))}</td>
                </tr>
              )
            )
          })}
        </tbody>
      </table>
    </div>
  )
})
