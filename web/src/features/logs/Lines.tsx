import { memo, useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState, type CSSProperties, type KeyboardEvent, type MouseEvent, type ReactElement } from 'react'
import { cn } from '@/lib/cn'
import { clockTime, dayLabel } from '@/lib/format'
import { still } from '@/lib/motion'
import { beginsAt, type Chunk, chunked, type Column, FAILS, FULL, GOES_ON, type Line, type Mark, messageAt, pieces, SAME_PLACE, SAME_SERVICE, SAME_TIME } from './line'
import { LinesFoot } from './LinesFoot'

/** How near the first or the last line someone comes before more is read, in pixels. */
const NEAR = 1500
/** At the newest line, give or take a little. */
const AT_END = 24

const none: never[] = []

interface Look {
  columns: Column[]
  wrap: boolean
  brief: boolean
  fields: boolean
  words: string[]
}

/**
 * Lines of a log, as wide as their place (experience.md, "Logs"): the time, a few short words, the
 * message, and a red bar before what failed. The list stands on its newest line and follows it;
 * whoever reads further up, or opens a line, is left where they are.
 *
 * It is laid out from its end (column-reverse with one child), so that older lines arrive above
 * without moving what is on the screen. Lines are drawn in chunks the browser skips while they are
 * out of sight; they stay in the page, for its own search and for marking text over many of them.
 */
export function Lines({
  label,
  lines,
  columns = none,
  wrap = true,
  brief = false,
  fields = true,
  words = none,
  start,
  selected = null,
  onSelect,
  onOlder,
  onNewer,
  onNewest,
  onReading,
  note,
}: {
  label: string
  lines: Line[]
  columns?: Column[]
  /** Off, a line is one line, cut at the end of its place. */
  wrap?: boolean
  /** Only the beginning of a very long message: the whole of it is a press away. */
  brief?: boolean
  /** The fields of structured lines, after their message. */
  fields?: boolean
  /** What was searched for, marked where it stands. */
  words?: string[]
  /** The line to begin at, instead of the newest. */
  start?: string
  selected?: string | null
  onSelect?: (key: string | null) => void
  /** Reads further back, or further on; left out when there is nothing more. */
  onOlder?: () => void
  onNewer?: () => void
  /** Leads to the newest line when it is not in the list. */
  onNewest?: () => void
  /** Whether someone reads what is there, or the list follows what comes. */
  onReading?: (reading: boolean) => void
  /** What is wrong with the list while it shows: a server that has stopped answering. */
  note?: string
}) {
  const box = useRef<HTMLDivElement>(null)
  const content = useRef<HTMLDivElement>(null)
  const [chunks, setChunks] = useState<Chunk[]>(() => chunked(lines, []))
  const [drawn, setDrawn] = useState(lines)
  if (drawn !== lines) {
    setDrawn(lines)
    setChunks(chunked(lines, chunks))
  }
  /** The lines of the open message: a stack trace is one, not twenty. */
  const open = useMemo(() => {
    const at = selected ? lines.findIndex((l) => l.key === selected) : -1
    return at < 0 ? none : messageAt(lines, at)
  }, [lines, selected])
  const openKeys = useMemo(() => new Set(open.map((i) => lines[i].key)), [open, lines])
  const [away, setAway] = useState(false)
  const follows = useRef(true)
  /** The line whose place is kept while it does not follow, and how far below the top it stands. */
  const held = useRef<{ key: string; y: number } | null>(null)
  /** Closing the line that was opened from the end goes back to following. */
  const resume = useRef(false)
  const was = useRef<string | null>(null)
  /** The next scroll is the list's own, not a person's. */
  const own = useRef(false)
  /** It is on its way to the newest line, until a person takes over. */
  const going = useRef(false)
  const stop = () => void (going.current = false)

  const hold = useCallback((row?: HTMLElement | null) => {
    const el = box.current
    if (!el) return
    const r = el.getBoundingClientRect()
    row ??= document.elementFromPoint(r.left + r.width / 2, r.top + 40)?.closest<HTMLElement>('[data-line]')
    // After a long way what is there may not be drawn yet: nothing is held rather than the place left behind.
    held.current = row && el.contains(row) ? { key: row.dataset.line!, y: row.getBoundingClientRect().top - r.top } : null
  }, [])

  const scrollBy = (el: HTMLElement, y: number) => {
    const before = el.scrollTop
    el.scrollTop += y
    if (el.scrollTop !== before) own.current = true
  }

  /** After something changed the height of the lines: what was read stays where it was. */
  const keep = useCallback(() => {
    const el = box.current
    if (!el) return
    if (follows.current) {
      // What arrives on the way there cuts a smooth scroll short.
      if (going.current) toEnd(el)
      return
    }
    const h = held.current
    if (!h) return hold()
    const row = rowOf(el, h.key)
    const moved = row ? row.getBoundingClientRect().top - el.getBoundingClientRect().top - h.y : 0
    if (Math.abs(moved) >= 1) scrollBy(el, moved)
  }, [hold])

  const look = useCallback(() => {
    const el = box.current
    if (!el) return
    const below = -el.scrollTop
    setAway(below > AT_END || !!onNewer)
    onReading?.(!follows.current)
    if (el.scrollHeight - el.clientHeight - below < NEAR) onOlder?.()
    if (below < NEAR) onNewer?.()
  }, [onReading, onNewer, onOlder])

  // It begins at the line that was asked for, in the middle of its place.
  useLayoutEffect(() => {
    const el = box.current
    const row = el && start ? rowOf(el, start) : null
    if (!row) return
    follows.current = false
    row.scrollIntoView({ block: 'center' })
    hold(row)
    own.current = true
    // Only as it begins: afterwards the reader moves it.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [])

  useLayoutEffect(() => {
    keep()
    look()
  }, [chunks, columns, wrap, fields, keep, look])

  useEffect(() => {
    if (!box.current || !content.current) return
    const resized = new ResizeObserver(() => {
      keep()
      look()
    })
    resized.observe(box.current)
    resized.observe(content.current)
    return () => resized.disconnect()
  }, [keep, look])

  useLayoutEffect(() => {
    const el = box.current
    const before = was.current
    was.current = selected
    if (!el) return
    // The router puts what scrolls back where it was left; this list knows its place by its lines.
    el.dataset.scrollRestorationId = `lines-${++places}`
    if (before === selected) return
    if (!selected) {
      if (resume.current) toEnd(el)
      follows.current ||= resume.current
      resume.current = false
      return
    }
    const rows = el.querySelectorAll<HTMLElement>('[data-open]')
    if (!rows.length) return
    if (!before) resume.current = follows.current
    follows.current = false
    // All of it in sight; of what is longer than the list, its beginning.
    const above = rows[0].getBoundingClientRect().top - el.getBoundingClientRect().top - 40
    const below = rows[rows.length - 1].getBoundingClientRect().bottom - el.getBoundingClientRect().bottom + 24
    if (above < 0 || below > 0) {
      if (before) scrollBy(el, above < 0 ? above : Math.min(above, below))
      else {
        rows[0].scrollIntoView({ block: 'center' })
        own.current = true
      }
    }
    hold(rows[0])
  }, [selected, hold])

  const onScroll = () => {
    const el = box.current!
    if (own.current) own.current = false
    else if (going.current) going.current = el.scrollTop < -1
    else {
      // A line that is open is being read, even at the end.
      follows.current = -el.scrollTop <= AT_END && (!selected || !resume.current)
      if (!follows.current) resume.current = false
      hold()
    }
    look()
  }

  const onClick = (e: MouseEvent) => {
    const row = (e.target as HTMLElement).closest<HTMLElement>('[data-line]')
    // Who marks a part of a line to copy it does not want it opened.
    if (!row || !onSelect || window.getSelection()?.toString()) return
    const at = lines.findIndex((l) => l.key === row.dataset.line)
    if (at >= 0) onSelect(open.includes(at) ? null : beginning(at))
  }

  const beginning = (at: number) => lines[messageAt(lines, at)[0]].key

  const onKeyDown = (e: KeyboardEvent) => {
    const step = { ArrowUp: -1, ArrowDown: 1 }[e.key]
    if (!onSelect || !step || e.metaKey || e.ctrlKey || e.altKey || !lines.length) return
    e.preventDefault()
    // Without an open line the arrows begin at the last one in sight.
    if (!open.length) {
      const at = lines.findIndex((l) => l.key === lastInSight(box.current!))
      return void (at >= 0 && onSelect(beginning(at)))
    }
    let next = open[0] + step
    while (lines[next] && !beginsAt(lines, next)) next += step
    if (lines[next]) onSelect(lines[next].key)
  }

  const days: Array<{ day: string; chunks: Array<{ chunk: Chunk; open?: Set<string> }> }> = []
  let before = 0
  for (const chunk of chunks) {
    const n = chunk.lines.length
    const part = { chunk, open: open.some((i) => i >= before && i < before + n) ? openKeys : undefined }
    const d = days.at(-1)
    if (d?.day === chunk.day) d.chunks.push(part)
    else days.push({ day: chunk.day, chunks: [part] })
    before += n
  }
  const today = new Date().toDateString()
  const dated = days.length > 1 || (days.length === 1 && days[0].day !== today)
  const template = ['8ch', ...columns.map((c) => c.width), 'minmax(0,1fr)'].join(' ')

  return (
    // It reaches over the gap above it, where the lines that leave at the top fade out.
    <div className="relative -mt-3 min-h-0 min-w-0 flex-1">
      <div
        ref={box}
        role={onSelect ? 'listbox' : 'log'}
        aria-label={label}
        aria-live="off"
        aria-activedescendant={open.length ? `line-${lines[open[0]].key}` : undefined}
        tabIndex={0}
        onScroll={onScroll}
        onWheel={stop}
        onPointerDown={stop}
        onClick={onClick}
        onKeyDown={(e) => {
          stop()
          onKeyDown(e)
        }}
        style={{ '--cols': template } as CSSProperties}
        className="absolute inset-0 flex flex-col-reverse overflow-x-hidden overflow-y-auto overscroll-contain font-mono text-caption leading-5 [--side:20px] [mask-image:linear-gradient(transparent_2px,black_12px)] [overflow-anchor:none] focus-visible:-outline-offset-3"
      >
        <div ref={content} className={cn('mb-auto w-full shrink-0 pb-(--tail)', !dated && 'pt-3')}>
          {days.map((d) => (
            <div key={d.day} role={onSelect ? 'group' : undefined} aria-label={onSelect ? dayLabel(d.chunks[0].chunk.lines[0].ts) : undefined}>
              {dated && (
                <p
                  aria-hidden
                  className={cn(
                    'z-[1] bg-linear-to-b from-bg from-75% to-transparent px-(--side) pt-3 pb-3 font-sans text-caption font-medium text-fg-muted select-none',
                    d.day !== today && 'sticky top-0',
                  )}
                >
                  {dayLabel(d.chunks[0].chunk.lines[0].ts)}
                </p>
              )}
              {d.chunks.map((c) => (
                <Lot key={c.chunk.key} {...c} columns={columns} wrap={wrap} brief={brief} fields={fields} words={words} pressable={!!onSelect} />
              ))}
            </div>
          ))}
        </div>
      </div>
      <LinesFoot
        note={note}
        away={away}
        onNewest={() => {
          follows.current = true
          going.current = true
          resume.current = false
          if (onNewer) onNewest?.()
          if (box.current) toEnd(box.current, true)
        }}
      />
    </div>
  )
}

let places = 0

const rowOf = (el: HTMLElement, key: string) => el.querySelector<HTMLElement>(`[data-line="${CSS.escape(key)}"]`)

/** To the newest line: at once, or softly when it is near. */
function toEnd(el: HTMLElement, softly = false) {
  if (softly && !still() && -el.scrollTop < el.clientHeight) el.scrollTo({ top: 0, behavior: 'smooth' })
  else el.scrollTop = 0
}

function lastInSight(el: HTMLElement): string | undefined {
  const r = el.getBoundingClientRect()
  for (let y = r.bottom - 8; y > r.top; y -= 12) {
    const row = document.elementFromPoint(r.left + r.width / 2, y)?.closest<HTMLElement>('[data-line]')
    if (row && el.contains(row)) return row.dataset.line
  }
}

/** A chunk of lines, some of them open. It is drawn again only when one of these changes. */
const Lot = memo(function Lot({ chunk, open, pressable, ...look }: Look & { chunk: Chunk; open?: Set<string>; pressable: boolean }) {
  // The lines of one message are one block, and answer to the pointer together.
  const messages: ReactElement[][] = []
  chunk.lines.forEach((l, i) => {
    const row = <LineRow key={l.key} line={l} mark={chunk.marks[i]} selected={!!open?.has(l.key)} pressable={pressable} {...look} />
    if (i > 0 && chunk.marks[i] & GOES_ON) messages.at(-1)!.push(row)
    else messages.push([row])
  })
  // Few lines are drawn at once: the height the browser takes for those it skips is a guess, and corrected in sight.
  return (
    <div role="presentation" className={cn(chunk.lines.length === FULL && '[content-visibility:auto]')} style={{ containIntrinsicBlockSize: `auto ${chunk.lines.length * 24}px` }}>
      {messages.map((rows) =>
        rows.length === 1 ? (
          rows[0]
        ) : (
          <div key={rows[0].key} role="presentation" className="group/message [&>:not(:last-child)]:pb-0">
            {rows}
          </div>
        ),
      )}
    </div>
  )
})

/** One line. Its columns (--cols) and the room at its sides (--side) come from the list, so that every line has the same. */
export function LineRow({ line: l, mark, selected, pressable, columns, wrap, brief, fields, words }: Look & { line: Line; mark: Mark; selected: boolean; pressable: boolean }) {
  const goesOn = !!(mark & GOES_ON)
  const sameTime = !!(mark & SAME_TIME)
  // Whether the words before the message are the ones of the line above it: on a phone they have a row of their own.
  const told = goesOn || (sameTime && !!(mark & (columns.some((c) => c.id === 'replica') ? SAME_PLACE : SAME_SERVICE)))
  const shown = fields || !l.text ? l.fields : undefined
  return (
    <div
      id={pressable ? `line-${l.key}` : undefined}
      data-line={l.key}
      data-fails={mark & FAILS ? '' : undefined}
      data-open={selected ? '' : undefined}
      role={pressable ? 'option' : undefined}
      aria-selected={pressable ? selected && !goesOn : undefined}
      className={cn(
        'group/line relative grid gap-x-4 px-(--side) pb-0.5 [grid-template-columns:var(--cols)]',
        // The lines of a message stand as close as one that is wrapped.
        !goesOn && 'pt-0.5',
        // On a phone the message goes under the words before it, as wide as the screen.
        columns.length > 0 && 'max-sm:block max-sm:pb-1',
        columns.length > 0 && (told ? 'max-sm:pt-0' : 'max-sm:pt-1'),
        pressable && 'cursor-default group-hover/message:bg-surface-2 hover:bg-surface-2',
        selected && 'bg-surface-2',
        'data-fails:before:absolute data-fails:before:inset-y-0 data-fails:before:left-[calc(var(--side)-14px)] data-fails:before:w-[3px] data-fails:before:bg-danger',
      )}
    >
      <span className={cn('contents', columns.length > 0 && (told ? 'max-sm:hidden' : 'max-sm:flex max-sm:gap-3'))}>
        {/* Several lines of one second say it once; pointing at one says it again. */}
        <span
          className={cn(
            'text-fg-subtle tabular-nums select-none',
            (goesOn || (sameTime && !selected)) && 'opacity-0 group-hover/line:opacity-100',
            columns.length > 0 && 'max-sm:opacity-100',
          )}
        >
          {clockTime(l.ts)}
        </span>
        {columns.map((c) => (
          <span key={c.id} className={cn('min-w-0 truncate text-fg-muted tabular-nums select-none', c.end && 'sm:text-right')}>
            {!goesOn && l.cells?.[c.id]}
          </span>
        ))}
      </span>
      <span
        className={cn(
          'min-w-0 [tab-size:4]',
          wrap ? 'break-words whitespace-pre-wrap' : 'overflow-hidden text-ellipsis whitespace-pre',
          wrap && brief ? 'line-clamp-6' : columns.length > 0 && 'max-sm:block',
          l.aside && 'text-fg-subtle',
        )}
      >
        <Marked text={wrap ? l.text : l.text.replace(/\s*\n\s*/g, ' ')} words={words} />
        {shown?.map(([name, value], i) => (
          <span key={name} className="text-fg-subtle">
            {(i > 0 || l.text) && '  '}
            {name}=
            <span className="text-fg-muted">
              <Marked text={wrap ? value : value.replace(/\s*\n\s*/g, ' ')} words={words} />
            </span>
          </span>
        ))}
      </span>
    </div>
  )
}

function Marked({ text, words }: { text: string; words: string[] }) {
  const parts = pieces(text, words)
  if (parts.length === 1) return text
  return parts.map((p, i) =>
    i % 2 ? (
      <mark key={i} className="bg-fg/15 text-inherit">
        {p}
      </mark>
    ) : (
      p
    ),
  )
}
