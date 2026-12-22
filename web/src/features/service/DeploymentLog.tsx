import { ArrowDown } from 'lucide-react'
import { memo, useEffect, useImperativeHandle, useLayoutEffect, useMemo, useRef, useState, type ReactNode, type Ref } from 'react'
import { IconButton } from '@/components/ui/IconButton'
import { cn } from '@/lib/cn'
import { absoluteTime, clockTime } from '@/lib/format'
import type { DeploymentLogLine } from '@/lib/types'

export interface DeploymentLogHandle {
  /** Brings a line to the top, and stops following. */
  show: (seq: number) => void
}

/**
 * The log of one deployment, from its first line to its last (experience.md, "Logs"): time and message,
 * as wide as the window, a red bar at the left of an error. It follows what comes, and stops while
 * someone reads further up.
 */
export function DeploymentLog({ lines, query, empty, ref }: { lines: DeploymentLogLine[]; query: string; empty?: ReactNode; ref?: Ref<DeploymentLogHandle> }) {
  const [follow, setFollow] = useState(true)
  const scroller = useRef<HTMLDivElement>(null)
  const needle = query.trim().toLowerCase()
  const shown = useMemo(() => (needle ? lines.filter((l) => l.line.toLowerCase().includes(needle)) : lines), [lines, needle])

  useLayoutEffect(() => {
    const el = scroller.current
    if (el && follow) el.scrollTop = el.scrollHeight
  }, [shown, follow])

  // The page above it grows and shrinks (a reason, a search field): the newest line stays in view.
  useEffect(() => {
    const el = scroller.current
    if (!el || !follow) return
    const ro = new ResizeObserver(() => {
      el.scrollTop = el.scrollHeight
    })
    ro.observe(el)
    return () => ro.disconnect()
  }, [follow])

  useImperativeHandle(ref, () => ({
    show: (seq) => {
      setFollow(false)
      const el = scroller.current
      const line = el?.querySelector<HTMLElement>(`[data-seq="${seq}"]`)
      if (el && line) el.scrollTo({ top: el.scrollTop + line.getBoundingClientRect().top - el.getBoundingClientRect().top - 16, behavior: 'smooth' })
    },
  }))

  return (
    <div className="relative min-h-0 flex-1">
      <div
        ref={scroller}
        role="log"
        aria-live="off"
        aria-label="Log"
        tabIndex={0}
        onScroll={(e) => {
          const el = e.currentTarget
          setFollow(el.scrollHeight - el.scrollTop - el.clientHeight < 24)
        }}
        className="h-full overflow-y-auto overscroll-contain pt-5 pb-(--foot) [mask-image:linear-gradient(to_bottom,transparent_4px,#000_20px)] focus-visible:-outline-offset-2"
      >
        {shown.length === 0
          ? (needle && lines.length > 0 ? <p className="px-5 text-body text-fg-muted sm:pl-15">No lines match “{query.trim()}”.</p> : empty)
          : Array.from({ length: Math.ceil(shown.length / CHUNK) }, (_, i) => (
              <Lines key={i} lines={shown} from={i * CHUNK} to={Math.min(shown.length, (i + 1) * CHUNK)} needle={needle} />
            ))}
      </div>
      {!follow && shown.length > 0 && (
        <IconButton
          label="Newest"
          onClick={() => {
            const el = scroller.current
            el?.scrollTo({ top: el.scrollHeight, behavior: 'smooth' })
          }}
          className="absolute right-4 bottom-[calc(var(--foot)-72px)] bg-material text-fg shadow-float backdrop-blur-xl backdrop-saturate-150 animate-rise max-md:bottom-[calc(var(--foot)-16px)]"
        >
          <ArrowDown className="size-[18px]" />
        </IconButton>
      )}
    </div>
  )
}

/** Lines are only ever added, so a full piece of the log is drawn once, and one out of sight not at all. */
const CHUNK = 200

const Lines = memo(
  function Lines({ lines, from, to, needle }: { lines: DeploymentLogLine[]; from: number; to: number; needle: string }) {
    return (
      <div className="font-mono text-caption leading-[1.6] [contain-intrinsic-size:auto_4160px] [content-visibility:auto]">
        {lines.slice(from, to).map((l, i) => {
          const before = lines[from + i - 1]
          return <Line key={l.seq} l={l} again={!!before && clockTime(before.ts) === clockTime(l.ts)} needle={needle} />
        })}
      </div>
    )
  },
  (a, b) => a.from === b.from && a.to === b.to && a.needle === b.needle && a.lines[a.from]?.seq === b.lines[b.from]?.seq && a.lines[a.to - 1]?.seq === b.lines[b.to - 1]?.seq,
)

/** `again`: it came in the same second as the one before, so its time waits for the pointer. */
function Line({ l, again, needle }: { l: DeploymentLogLine; again: boolean; needle: string }) {
  const failed = l.level === 'error' || l.line.startsWith('✖')
  // Servera's own lines stand out from what the build and the app print under them.
  const own = !/^\s/.test(l.line)
  const text = l.line.replace(/^(▸|✖|✔) /, '').replace(/^ {2}│ /, '  ')
  const indent = Math.min(text.search(/\S|$/), 12)
  return (
    <div data-seq={l.seq} className="group relative flex pr-5 pl-5 sm:pr-6 sm:pl-15">
      {failed && <span aria-hidden className="absolute inset-y-0 left-2 w-[3px] bg-danger sm:left-[46px]" />}
      <time dateTime={l.ts} title={absoluteTime(l.ts)} className={cn('w-20 shrink-0 text-fg-subtle tabular-nums select-none max-sm:hidden', again && 'opacity-0 group-hover:opacity-100')}>
        {clockTime(l.ts)}
      </time>
      <span
        // A line that wraps goes on under its own beginning, not under the time.
        style={indent ? { paddingLeft: `${indent}ch`, textIndent: `-${indent}ch` } : undefined}
        className={cn('min-w-0 flex-1 break-words whitespace-pre-wrap', own || failed ? 'text-fg' : 'text-fg-muted')}
      >
        {needle ? marked(text, needle) : text || ' '}
      </span>
    </div>
  )
}

function marked(text: string, needle: string): ReactNode {
  const lower = text.toLowerCase()
  const out: ReactNode[] = []
  for (let i = 0, n = 0; i < text.length; n++) {
    const j = lower.indexOf(needle, i)
    if (j < 0) {
      out.push(text.slice(i))
      break
    }
    out.push(
      text.slice(i, j),
      <mark key={n} className="bg-warning/30 text-inherit">
        {text.slice(j, j + needle.length)}
      </mark>,
    )
    i = j + needle.length
  }
  return out
}
