import { Check, ChevronDown, ChevronLeft, ChevronRight, X } from 'lucide-react'
import { useEffect, useRef, useState, type KeyboardEvent } from 'react'
import { Button } from '@/components/ui/Button'
import { MenuContent, MenuItem, MenuRoot, MenuTrigger } from '@/components/ui/Menu'
import { PopoverAnchor, PopoverContent, PopoverRoot } from '@/components/ui/Popover'
import { cn } from '@/lib/cn'
import { absoluteDate, clockTime, monthYear, shortDate } from '@/lib/format'
import { atMinute, backMs, isBack, offered, readClock, type Span, spanName, stepOf } from './range'

/**
 * What the lines cover, in words, and the way to change it: one of the usual spans back from now, or
 * one set by day and time. A chosen one can be left with one press.
 */
export function RangeButton({ span, chosen, onChange }: { span: Span; chosen: boolean; /** Nothing: as far back as it needs to go. */ onChange: (span: Span | undefined) => void }) {
  const [custom, setCustom] = useState(false)
  const button = useRef<HTMLButtonElement>(null)
  const back = () => button.current?.focus({ preventScroll: true })
  return (
    <PopoverRoot
      open={custom}
      onOpenChange={(open) => {
        setCustom(open)
        // Who left it by pressing somewhere else has the focus there.
        if (!open && document.activeElement?.closest('[role=dialog]')) back()
      }}
    >
      <PopoverAnchor asChild>
        <span className="flex h-9 min-w-0 shrink-0 items-center rounded-full bg-surface-2 text-body font-medium transition-colors hover:bg-surface-3">
          <MenuRoot>
            <MenuTrigger asChild>
              <button
                ref={button}
                type="button"
                className={cn('touch flex h-full min-w-0 items-center gap-1.5 rounded-full pl-4 whitespace-nowrap tabular-nums', chosen ? 'pr-1' : 'pr-3')}
              >
                {spanName(span)}
                {!chosen && <ChevronDown aria-hidden className="size-4 text-fg-muted" />}
              </button>
            </MenuTrigger>
            <MenuContent onCloseAutoFocus={(e) => custom && e.preventDefault()}>
              {offered(span).map((p) => (
                <MenuItem key={p.from} onSelect={() => onChange({ from: p.from })}>
                  <span className="flex-1">{p.name}</span>
                  {p.from === span.from && <Check aria-label="Current" className="size-4" />}
                </MenuItem>
              ))}
              <MenuItem onSelect={() => setCustom(true)}>
                <span className="flex-1">Custom…</span>
                {!isBack(span.from) && chosen && <Check aria-label="Current" className="size-4" />}
              </MenuItem>
            </MenuContent>
          </MenuRoot>
          {chosen && (
            <button
              type="button"
              aria-label="Clear Range"
              onClick={() => {
                back()
                onChange(undefined)
              }}
              className="mr-1 inline-flex size-7 shrink-0 items-center justify-center rounded-full text-fg-muted transition-colors hover:text-fg"
            >
              <X className="size-4" />
            </button>
          )}
        </span>
      </PopoverAnchor>
      <PopoverContent align="end" focusPanel label="Custom range" className="w-[296px] p-4">
        <CustomSpan
          span={span}
          onDone={(s) => {
            setCustom(false)
            back()
            onChange(s)
          }}
        />
      </PopoverContent>
    </PopoverRoot>
  )
}

const WEEKDAYS = ['Mo', 'Tu', 'We', 'Th', 'Fr', 'Sa', 'Su']
const dayOf = (d: Date) => new Date(d.getFullYear(), d.getMonth(), d.getDate())
const minuteOf = (d: Date) => d.getHours() * 60 + d.getMinutes()
const clock = (d: Date) => clockTime(d.toISOString(), { seconds: false })

/** Two times, each a day and a clock. The first day pressed is taken whole; a later one ends the span. One that ends now goes on with the time. */
function CustomSpan({ span, onDone }: { span: Span; onDone: (s: Span) => void }) {
  const [now] = useState(() => new Date())
  const [from, setFrom] = useState(() => (isBack(span.from) ? new Date(Math.floor((now.getTime() - backMs(span.from)) / 60_000) * 60_000) : new Date(span.from)))
  const [until, setUntil] = useState(() => (span.until ? new Date(span.until) : now))
  const [month, setMonth] = useState(() => new Date(until.getFullYear(), until.getMonth(), 1))
  const [first, setFirst] = useState(true)

  // A span that ends at midnight ends with the day before.
  const last = dayOf(new Date(until.getTime() - 1))
  const start = dayOf(from)
  const cells = [
    ...Array<null>((month.getDay() + 6) % 7).fill(null),
    ...Array.from({ length: new Date(month.getFullYear(), month.getMonth() + 1, 0).getDate() }, (_, i) => new Date(month.getFullYear(), month.getMonth(), i + 1)),
  ]
  const next = new Date(month.getFullYear(), month.getMonth() + 1, 1)
  const press = (day: Date) => {
    const end = atMinute(day, 24 * 60)
    if (first || day < start) {
      setFrom(day)
      setFirst(false)
    } else setFirst(true)
    setUntil(end > now ? now : end)
  }
  const valid = from < until

  // One day is a stop for Tab, and the arrows go on from it, into the months beside this one.
  const days = useRef<HTMLDivElement>(null)
  const [at, setAt] = useState(last)
  const [moved, setMoved] = useState(0)
  const here = cells.filter((d) => d !== null && d <= now)
  const stop = here.find((d) => +d! === +at) ?? here.find((d) => +d! === +last) ?? here.at(-1)
  useEffect(() => {
    if (moved) days.current?.querySelector<HTMLElement>('[tabindex="0"]')?.focus()
  }, [moved])
  const onDays = (e: KeyboardEvent) => {
    if (!stop) return
    const step = stepOf(e.key, (stop.getDay() + 6) % 7)
    if (!step) return
    e.preventDefault()
    const next = new Date(stop.getFullYear(), stop.getMonth() + (step.months ?? 0), stop.getDate() + (step.days ?? 0))
    const to = next > now ? dayOf(now) : next
    setAt(to)
    setMonth(new Date(to.getFullYear(), to.getMonth(), 1))
    setMoved((n) => n + 1)
  }

  return (
    <form
      onSubmit={(e) => {
        e.preventDefault()
        if (valid) onDone({ from: from.toISOString(), until: until === now ? undefined : until.toISOString() })
      }}
    >
      <div className="flex items-center">
        <span aria-live="polite" className="flex-1 pl-1 text-body font-semibold">{monthYear(month.toISOString())}</span>
        <button type="button" aria-label="Previous Month" onClick={() => setMonth(new Date(month.getFullYear(), month.getMonth() - 1, 1))} className={step}>
          <ChevronLeft className="size-[18px]" />
        </button>
        <button type="button" aria-label="Next Month" disabled={next > now} onClick={() => setMonth(next)} className={step}>
          <ChevronRight className="size-[18px]" />
        </button>
      </div>
      <div ref={days} onKeyDown={onDays} className="mt-1 grid grid-cols-7 text-center">
        {WEEKDAYS.map((w) => (
          <span key={w} aria-hidden className="py-1.5 text-micro text-fg-subtle">
            {w}
          </span>
        ))}
        {cells.map((d, i) => {
          if (!d) return <span key={i} />
          const [isFirst, isLast] = [+d === +start, +d === +last]
          const inside = d >= start && d <= last
          const several = inside && +start !== +last
          return (
            <span
              key={i}
              className={cn(
                'my-px',
                // The band runs from the middle of the first day to the middle of the last, under their discs.
                several && isFirst && i % 7 < 6 && 'bg-linear-to-r from-transparent from-50% to-surface-3 to-50%',
                several && isLast && i % 7 > 0 && 'bg-linear-to-l from-transparent from-50% to-surface-3 to-50%',
                several && !isFirst && !isLast && cn('bg-surface-3', i % 7 === 0 && 'rounded-l-full', i % 7 === 6 && 'rounded-r-full'),
              )}
            >
              <button
                type="button"
                disabled={d > now}
                tabIndex={d === stop ? 0 : -1}
                onClick={() => {
                  setAt(d)
                  press(d)
                }}
                aria-pressed={inside}
                aria-label={absoluteDate(d.toISOString())}
                className={cn(
                  'size-8 rounded-full text-caption tabular-nums transition-colors disabled:text-fg-subtle/50',
                  isFirst || isLast ? 'bg-accent font-medium text-accent-fg' : 'enabled:hover:bg-surface-3',
                )}
              >
                {d.getDate()}
              </button>
            </span>
          )
        })}
      </div>
      <div className="mt-3 flex flex-col gap-2">
        <Moment label="From" day={start} at={from} onChange={(m) => setFrom(atMinute(start, m))} />
        <Moment label="Until" day={last} at={until} onChange={(m) => setUntil(atMinute(last, m))} />
      </div>
      <Button type="submit" variant="primary" disabled={!valid} className="mt-4 w-full">
        Show
      </Button>
    </form>
  )
}

const step = 'inline-flex size-8 items-center justify-center rounded-full text-fg-muted transition-colors hover:bg-surface-3 hover:text-fg disabled:opacity-30'

/** One end of the span: its day as chosen above, and its time as it is typed. */
function Moment({ label, day, at, onChange }: { label: string; day: Date; at: Date; onChange: (minutes: number) => void }) {
  const said = minuteOf(at) === 0 && at > day ? '24:00' : clock(at)
  const [text, setText] = useState<string | null>(null)
  const wrong = text !== null && readClock(text) === undefined
  return (
    <label className="flex items-center gap-2 pl-1 text-body pointer-coarse:text-subtitle">
      <span className="w-11 text-fg-muted">{label}</span>
      <span className="flex-1">{shortDate(day.toISOString())}</span>
      <input
        value={text ?? said}
        inputMode="numeric"
        aria-label={`${label}, time`}
        aria-invalid={wrong}
        onFocus={(e) => e.target.select()}
        onChange={(e) => {
          setText(e.target.value)
          const m = readClock(e.target.value)
          if (m !== undefined) onChange(m)
        }}
        onBlur={() => setText(null)}
        className="h-9 w-[76px] rounded-control bg-[var(--field)] text-center tabular-nums outline-none focus:bg-bg focus:shadow-[inset_0_0_0_1.5px_var(--fg)] aria-invalid:shadow-[inset_0_0_0_1.5px_var(--danger)]"
      />
    </label>
  )
}
