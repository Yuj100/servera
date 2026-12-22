import { useEffect, useLayoutEffect, useRef, useState, type PointerEvent } from 'react'
import { Dot } from '@/components/Pane'
import { cn } from '@/lib/cn'
import { pluralize } from '@/lib/format'
import { roundName, roundTimes, spanName, type Span } from './range'

export interface Bar {
  /** When its step begins. */
  ts: string
  total: number
  errors: number
}

/**
 * How much was written over the span, and how much of it failed: a low map of the lines under it.
 * Pressing a bar goes into its step, dragging over some goes into theirs.
 */
export function Histogram({ bars, what, onPick, className }: { bars: Bar[] | undefined; what: string; onPick: (span: Required<Span>) => void; className?: string }) {
  const box = useRef<HTMLDivElement>(null)
  const [width, setWidth] = useState(0)
  const [at, setAt] = useState<number | null>(null)
  const [start, setStart] = useState<number | null>(null)
  useLayoutEffect(() => {
    const el = box.current
    if (!el) return
    const resized = new ResizeObserver(() => setWidth(el.clientWidth))
    resized.observe(el)
    return () => resized.disconnect()
  }, [])
  useEffect(() => {
    if (start === null) return
    // Escape gives up the span being drawn, and nothing else on the page hears it.
    const onKey = (e: globalThis.KeyboardEvent) => {
      if (e.key !== 'Escape') return
      e.stopImmediatePropagation()
      setStart(null)
    }
    window.addEventListener('keydown', onKey, { capture: true })
    return () => window.removeEventListener('keydown', onKey, { capture: true })
  }, [start])

  const n = bars?.length ?? 0
  const step = n > 1 ? Date.parse(bars![1].ts) - Date.parse(bars![0].ts) : 60_000
  const max = Math.max(1, ...(bars ?? []).map((b) => b.total))
  const from = n ? Date.parse(bars![0].ts) : 0
  const until = from + n * step
  const labels = n && width ? roundTimes(from, until, Math.max(2, Math.floor(width / 100))) : undefined
  const indexAt = (e: PointerEvent) => {
    const r = box.current!.getBoundingClientRect()
    return Math.min(n - 1, Math.max(0, Math.floor(((e.clientX - r.left) / r.width) * n)))
  }
  // What the pointer is over: a step, or all of them from where the drag began.
  const [a, b] = at === null || at >= n ? [0, -1] : start === null ? [at, at] : [Math.min(start, at), Math.max(start, at)]
  const seen = (bars ?? []).slice(a, b + 1)
  const span = seen.length ? { from: seen[0].ts, until: new Date(Date.parse(seen[seen.length - 1].ts) + step).toISOString() } : null
  const sum = (k: 'total' | 'errors') => seen.reduce((s, x) => s + x[k], 0)
  const all = (bars ?? []).reduce((s, x) => ({ total: s.total + x.total, errors: s.errors + x.errors }), { total: 0, errors: 0 })

  return (
    <div className={cn('relative select-none', className)}>
      <div
        ref={box}
        role="img"
        aria-label={bars ? `${pluralize(all.total, what)}, ${pluralize(all.errors, 'error')}` : `${what}s over time`}
        className="relative flex h-10 cursor-default touch-pan-y items-end"
        onPointerMove={(e) => n && setAt(indexAt(e))}
        onPointerLeave={() => start === null && setAt(null)}
        onPointerDown={(e) => {
          if (!n || e.button !== 0) return
          e.currentTarget.setPointerCapture(e.pointerId)
          setAt(indexAt(e))
          setStart(indexAt(e))
        }}
        onPointerUp={() => {
          if (start !== null && span && (a !== b || sum('total') > 0)) {
            onPick(span)
            setAt(null)
          }
          setStart(null)
        }}
        onPointerCancel={() => {
          setStart(null)
          setAt(null)
        }}
      >
        {!bars && <span aria-hidden className="h-0.5 w-full rounded-full bg-surface-2 animate-appear" />}
        {bars?.map((x, i) => {
          const share = (v: number) => (v ? `max(2px, ${(v / max) * 100}%)` : 0)
          return (
            <span key={x.ts} className={cn('flex h-full min-w-0 flex-1 items-end px-px', seen.length > 0 && start !== null && (i < a || i > b) && 'opacity-40')}>
              <span className={cn('relative flex w-full flex-col justify-end overflow-hidden', !x.total && 'h-0.5 bg-surface-2')} style={x.total ? { height: share(x.total), borderRadius: '2px 2px 0 0' } : undefined}>
                <span className={cn('absolute inset-0 transition-colors', i >= a && i <= b ? 'bg-fg-subtle/60' : 'bg-fg-subtle/30')} hidden={!x.total} />
                {x.errors > 0 && <span className="relative w-full bg-danger" style={{ height: `max(2px, ${(x.errors / x.total) * 100}%)` }} />}
              </span>
            </span>
          )
        })}
      </div>
      <div aria-hidden className="relative mt-1 h-4 text-micro leading-4 text-fg-subtle tabular-nums">
        {labels?.at.map((t) => {
          const x = ((t - from) / (until - from)) * width
          return x < 24 || x > width - 24 ? null : (
            <span key={t} className="absolute -translate-x-1/2 whitespace-nowrap" style={{ left: x }}>
              {roundName(t, labels.step)}
            </span>
          )
        })}
      </div>
      {span && (
        <div
          role="status"
          className="pointer-events-none absolute top-full z-20 mt-1 -translate-x-1/2 rounded-control bg-material px-3 py-2 text-caption whitespace-nowrap tabular-nums shadow-float backdrop-blur-xl backdrop-saturate-150"
          style={{ left: `clamp(90px, ${((a + b + 1) / 2 / n) * 100}%, calc(100% - 90px))` }}
        >
          <p className="text-fg-muted">{spanName(span)}</p>
          <p>{pluralize(sum('total'), what)}</p>
          {sum('errors') > 0 && (
            <p className="flex items-center gap-1.5">
              <Dot tone="danger" className="size-1.5" />
              {pluralize(sum('errors'), 'error')}
            </p>
          )}
        </div>
      )}
    </div>
  )
}
