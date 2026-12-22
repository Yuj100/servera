import { CalendarClock, ChevronLeft, ChevronRight } from 'lucide-react'
import { useState } from 'react'
import { PopoverContent, PopoverRoot, PopoverTrigger } from '@/components/ui/Popover'
import { cn } from '@/lib/cn'
import { absoluteDate, absoluteTime, monthYear } from '@/lib/format'

const DAY = 86_400_000
const WEEKDAYS = ['Mo', 'Tu', 'We', 'Th', 'Fr', 'Sa', 'Su']
const PRESETS = [
  { label: '5 minutes ago', ms: 5 * 60_000 },
  { label: '1 hour ago', ms: 3_600_000 },
  { label: '1 day ago', ms: DAY },
]

const startOfDay = (t: number) => {
  const d = new Date(t)
  d.setHours(0, 0, 0, 0)
  return d.getTime()
}
const pad = (n: number) => String(n).padStart(2, '0')

/**
 * Picks a second inside a recovery window, in the browser's time zone: days outside the window
 * cannot be chosen, and the time is held between the window's ends.
 */
export function PointInTimePicker({
  value,
  onChange,
  min,
  max,
  onOpen,
  disabled,
}: {
  value: Date | null
  onChange: (d: Date) => void
  min: Date
  max: Date
  /** Opening the picker: the caller moves "now" forward. */
  onOpen?: () => void
  disabled?: boolean
}) {
  const [open, setOpen] = useState(false)
  const [month, setMonth] = useState(() => {
    const d = new Date(value ?? max)
    return new Date(d.getFullYear(), d.getMonth(), 1)
  })
  const lo = min.getTime()
  const hi = max.getTime()
  const clamp = (t: number) => Math.min(hi, Math.max(lo, t))
  const chosen = value?.getTime() ?? null

  // The month's days, Monday first, with the days before the 1st left empty.
  const first = month.getTime()
  const lead = (month.getDay() + 6) % 7
  const days = new Date(month.getFullYear(), month.getMonth() + 1, 0).getDate()
  const cells = [...Array<null>(lead).fill(null), ...Array.from({ length: days }, (_, i) => new Date(month.getFullYear(), month.getMonth(), i + 1).getTime())]
  const inWindow = (day: number) => day + DAY > lo && day <= hi
  const canPrev = first > startOfDay(lo)
  const canNext = new Date(month.getFullYear(), month.getMonth() + 1, 1).getTime() <= hi

  const pickDay = (day: number) => {
    // The time of day stays what it was (or now's), moved inside the window.
    const base = new Date(chosen ?? hi)
    const d = new Date(day)
    d.setHours(base.getHours(), base.getMinutes(), base.getSeconds(), 0)
    onChange(new Date(clamp(d.getTime())))
  }
  const pickClock = (clock: string) => {
    const [h, m, s] = clock.split(':').map(Number)
    if ([h, m].some((n) => Number.isNaN(n)) || h > 23 || m > 59 || (s ?? 0) > 59) return
    const d = new Date(startOfDay(chosen ?? hi))
    d.setHours(h, m, s || 0, 0)
    onChange(new Date(clamp(d.getTime())))
  }
  const day = chosen !== null ? startOfDay(chosen) : null
  const presets = PRESETS.filter((p) => hi - p.ms >= lo)

  return (
    <PopoverRoot
      open={open}
      onOpenChange={(o) => {
        if (o) onOpen?.()
        setOpen(o)
      }}
    >
      <PopoverTrigger asChild>
        <button
          type="button"
          disabled={disabled}
          className="flex h-9 w-full items-center gap-2 rounded-control bg-[var(--field)] px-3 text-left text-body shadow-[inset_0_0_0_1px_var(--border-strong)] transition-shadow focus-visible:shadow-[inset_0_0_0_1px_var(--fg-subtle),0_0_0_4px_var(--accent-soft)] focus-visible:outline-none disabled:opacity-60"
        >
          <CalendarClock className="size-4 shrink-0 text-fg-subtle" aria-hidden />
          <span className={cn('flex-1 truncate', !value && 'text-fg-subtle')}>
            {value ? absoluteTime(value.toISOString()) : 'Choose a time'}
          </span>
        </button>
      </PopoverTrigger>
      <PopoverContent className="w-[17.5rem] p-3">
        {presets.length > 0 && (
          <div className="mb-3 flex flex-wrap gap-1.5">
            {presets.map((p) => (
              <button
                key={p.label}
                type="button"
                className="rounded-full px-2.5 py-1 text-xs text-fg-muted shadow-[inset_0_0_0_1px_var(--border-strong)] hover:bg-surface-2 hover:text-fg"
                onClick={() => onChange(new Date(clamp(Date.now() - p.ms)))}
              >
                {p.label}
              </button>
            ))}
          </div>
        )}

        <div className="mb-1 flex items-center">
          <span className="flex-1 text-body font-medium">
            {monthYear(month.toISOString())}
          </span>
          <button
            type="button"
            aria-label="Previous month"
            disabled={!canPrev}
            className="rounded-xs p-1 text-fg-muted hover:bg-surface-2 disabled:opacity-30"
            onClick={() => setMonth(new Date(month.getFullYear(), month.getMonth() - 1, 1))}
          >
            <ChevronLeft className="size-4" />
          </button>
          <button
            type="button"
            aria-label="Next month"
            disabled={!canNext}
            className="rounded-xs p-1 text-fg-muted hover:bg-surface-2 disabled:opacity-30"
            onClick={() => setMonth(new Date(month.getFullYear(), month.getMonth() + 1, 1))}
          >
            <ChevronRight className="size-4" />
          </button>
        </div>
        <div className="grid grid-cols-7 gap-0.5 text-center text-xs" role="grid">
          {WEEKDAYS.map((w) => (
            <span key={w} className="py-1 text-fg-subtle">
              {w}
            </span>
          ))}
          {cells.map((d, i) =>
            d === null ? (
              <span key={`lead-${i}`} />
            ) : (
              <button
                key={d}
                type="button"
                disabled={!inWindow(d)}
                aria-pressed={d === day}
                aria-label={absoluteDate(new Date(d).toISOString())}
                className={cn(
                  'h-8 rounded-xs tabular-nums transition-colors disabled:text-fg-subtle/40',
                  d === day ? 'bg-fg font-medium text-bg' : 'enabled:hover:bg-surface-2',
                  d === startOfDay(hi) && d !== day && 'font-semibold',
                )}
                onClick={() => pickDay(d)}
              >
                {new Date(d).getDate()}
              </button>
            ),
          )}
        </div>

        <label className="mt-3 flex items-center gap-2 text-xs text-fg-muted">
          Time
          {/* A 24-hour clock, with the times outside the window greyed out on its first and last day. */}
          <ClockSelects value={chosen} lo={lo} hi={hi} onPick={pickClock} />
        </label>
      </PopoverContent>
    </PopoverRoot>
  )
}

const range = (n: number) => Array.from({ length: n }, (_, i) => i)

/**
 * Hours, minutes and seconds as three short lists. A value that would leave the window is greyed
 * out: before its start on its first day, after now today.
 */
function ClockSelects({ value, lo, hi, onPick }: { value: number | null; lo: number; hi: number; onPick: (clock: string) => void }) {
  const t = value ?? hi
  const d = new Date(t)
  const [h, m, sec] = [d.getHours(), d.getMinutes(), d.getSeconds()]
  const day = startOfDay(t)
  // Whether any second from first to last (seconds into this day) falls inside the window.
  const open = (first: number, last: number) => day + last * 1000 + 999 >= lo && day + first * 1000 <= hi
  const set = (hh: number, mm: number, ss: number) => onPick(`${pad(hh)}:${pad(mm)}:${pad(ss)}`)
  const cls =
    'select-chevron h-8 flex-1 cursor-pointer appearance-none rounded-control bg-[var(--field)] bg-no-repeat pr-6 pl-2 text-body text-fg tabular-nums shadow-[inset_0_0_0_1px_var(--border-strong)] focus:outline-none'
  return (
    <span className="flex flex-1 items-center gap-1">
      <select aria-label="Hour" className={cls} value={value === null ? '' : h} onChange={(e) => set(Number(e.target.value), m, sec)}>
        {value === null && <option value="">––</option>}
        {range(24).map((x) => (
          <option key={x} value={x} disabled={!open(x * 3600, x * 3600 + 3599)}>
            {pad(x)}
          </option>
        ))}
      </select>
      <span className="text-fg-subtle">:</span>
      <select aria-label="Minute" className={cls} value={value === null ? '' : m} onChange={(e) => set(h, Number(e.target.value), sec)}>
        {value === null && <option value="">––</option>}
        {range(60).map((x) => (
          <option key={x} value={x} disabled={!open(h * 3600 + x * 60, h * 3600 + x * 60 + 59)}>
            {pad(x)}
          </option>
        ))}
      </select>
      <span className="text-fg-subtle">:</span>
      <select aria-label="Second" className={cls} value={value === null ? '' : sec} onChange={(e) => set(h, m, Number(e.target.value))}>
        {value === null && <option value="">––</option>}
        {range(60).map((x) => (
          <option key={x} value={x} disabled={!open(h * 3600 + m * 60 + x, h * 3600 + m * 60 + x)}>
            {pad(x)}
          </option>
        ))}
      </select>
    </span>
  )
}
