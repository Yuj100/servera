import { clockTime, RANGES, shortDate } from '@/lib/format'

/** What a log or its histogram covers: a span back from now ("6h"), or from one time to another. */
export interface Span {
  from: string
  until?: string
}

const SPAN = /^(\d+)([smh])$/
const UNIT = { s: 1000, m: 60_000, h: 3_600_000 }
const WORD = { s: 'second', m: 'minute', h: 'hour' }

export const isBack = (from: string) => SPAN.test(from)

/** The span an address asks for; nothing when it cannot be read. */
export function readSpan(from: string | undefined, until: string | undefined): Span | undefined {
  if (!from) return undefined
  const days = /^(\d+)d$/.exec(from)
  if (days) return { from: `${Number(days[1]) * 24}h` }
  if (isBack(from)) return { from }
  if (Number.isNaN(Date.parse(from))) return undefined
  return { from, until: until && Date.parse(until) > Date.parse(from) ? until : undefined }
}

/** How long a span back from now is: "6h" in milliseconds. */
export function backMs(from: string): number {
  const m = SPAN.exec(from)
  return m ? Number(m[1]) * UNIT[m[2] as keyof typeof UNIT] : NaN
}

/** Whether a moment lies in the span. */
export function covers({ from, until }: Span, at: number, now = Date.now()): boolean {
  return at >= (isBack(from) ? now - backMs(from) : Date.parse(from)) && (!until || at < Date.parse(until))
}

/** The spans the range control offers, as the server is asked for them. */
export const PRESETS = RANGES.map((r) => ({ from: `${r.hours}h`, name: r.name }))

/** What a menu of spans lists: the usual ones, and the one shown when it reaches back otherwise. */
export function offered({ from }: Span): { from: string; name: string }[] {
  if (!isBack(from)) return PRESETS
  const usual = PRESETS.map((p) => (backMs(p.from) === backMs(from) ? { ...p, from } : p))
  return usual.some((p) => p.from === from) ? usual : [...usual, { from, name: spanName({ from }) }].sort((a, b) => backMs(a.from) - backMs(b.from))
}

/** What a span is called on its control: "Last hour", "14:02 – 14:31", "20 Dec, 23:50 – 21 Dec, 00:10". */
export function spanName({ from, until }: Span, now = Date.now()): string {
  const m = SPAN.exec(from)
  if (m) {
    const preset = PRESETS.find((p) => backMs(p.from) === backMs(from))
    if (preset) return preset.name
    const n = Number(m[1])
    // 720h is what older links call 30 days.
    if (m[2] === 'h' && n % 24 === 0) return `Last ${n / 24} days`
    return `Last ${n === 1 ? '' : `${n} `}${WORD[m[2] as keyof typeof WORD]}${n === 1 ? '' : 's'}`
  }
  const today = new Date(now).toDateString()
  const day = (iso: string) => new Date(iso).toDateString()
  const seconds = [from, until].some((t) => t && Date.parse(t) % 60_000 !== 0)
  const clock = (iso: string) => clockTime(iso, { seconds })
  const dated = (iso: string) => `${shortDate(iso)}, ${clock(iso)}`
  const start = day(from) === today ? clock(from) : dated(from)
  if (!until) return `Since ${start}`
  // What ends at midnight ends with the day before; whole days are their dates.
  const closes = midnight(until)
  const last = closes ? new Date(Date.parse(until) - 1).toISOString() : until
  const end = closes ? `24:00${seconds ? ':00' : ''}` : clock(until)
  if (midnight(from) && closes) return day(from) === day(last) ? shortDate(from) : `${shortDate(from)} – ${shortDate(last)}`
  return day(from) === day(last) ? `${start} – ${end}` : `${dated(from)} – ${shortDate(last)}, ${end}`
}

const midnight = (iso: string) => {
  const d = new Date(iso)
  return d.getHours() === 0 && d.getMinutes() === 0 && d.getSeconds() === 0
}

/** The time a person typed, "9:05", "0905" or "9", as minutes of the day; nothing when it is none. */
export function readClock(text: string): number | undefined {
  const m = /^(\d{1,2})(?:[:.\s]?(\d{2}))?$/.exec(text.trim())
  if (!m) return undefined
  const [h, min] = [Number(m[1]), Number(m[2] ?? 0)]
  if (min > 59 || h > 24 || (h === 24 && min)) return undefined
  return h * 60 + min
}

/** A minute of a day. 24:00 is the next day's first. */
export function atMinute(day: Date, minutes: number): Date {
  return new Date(day.getFullYear(), day.getMonth(), day.getDate(), 0, minutes)
}

const DAY = 86_400_000
const STEPS = [
  1000, 5000, 10_000, 15_000, 30_000, 60_000, 2 * 60_000, 5 * 60_000, 10 * 60_000, 15 * 60_000, 30 * 60_000,
  3_600_000, 2 * 3_600_000, 3 * 3_600_000, 6 * 3_600_000, 12 * 3_600_000, DAY, 2 * DAY, 4 * DAY, 7 * DAY,
]

/**
 * Round times between two others, at most `most` of them: on the minute, the quarter, the hour of the
 * reader's own clock, and at midnight once they are days apart.
 */
export function roundTimes(from: number, until: number, most: number): { at: number[]; step: number } {
  for (const step of STEPS) {
    // Over many days a noon between each two of them says nothing.
    if ((until - from) / step > most + 1 || (step < DAY && until - from > 4 * DAY)) continue
    const at = timesOf(from, until, step)
    if (at.length <= most) return { at, step }
  }
  return { at: timesOf(from, until, 7 * DAY), step: 7 * DAY }
}

function timesOf(from: number, until: number, step: number): number[] {
  const at: number[] = []
  const d = new Date(from)
  d.setHours(0, 0, 0, 0)
  // Counted from the reader's midnight, so six hours apart means 00, 06, 12 and 18 wherever they are.
  while (d.getTime() <= until) {
    const next = new Date(d)
    next.setDate(next.getDate() + Math.max(1, step / DAY))
    // Midnight itself, not a day after the last one: when the clocks change, a day has 23 or 25 hours.
    for (let t = d.getTime(); t < next.getTime() && t <= until; t += step < DAY ? step : Infinity) if (t >= from) at.push(t)
    d.setTime(next.getTime())
  }
  return at
}

/** What a round time is called on an axis: the clock, or the day where one begins. */
export function roundName(t: number, step: number): string {
  const iso = new Date(t).toISOString()
  if (step >= DAY || (step >= 3_600_000 && midnight(iso))) return shortDate(iso)
  return clockTime(iso, { seconds: step < 60_000 })
}

/**
 * The times an axis of a width names and where each one stands: under its moment, but never over the
 * end, nor further before the start than there is room. One that had to move and would now touch the
 * next one is left out.
 */
export function axisTimes(from: number, until: number, width: number, room = 0): { t: number; name: string; x: number }[] {
  if (until <= from || !width) return []
  // However wide it is, eight are enough to read any moment off.
  const { at, step } = roundTimes(from, until, Math.max(2, Math.min(8, Math.floor(width / 84))))
  const all = at.map((t) => {
    const name = roundName(t, step)
    const half = name.length * 3.3
    const own = ((t - from) / (until - from)) * width
    return { t, name, half, own, x: Math.max(half - room, Math.min(own, width - half)) }
  })
  const free = (i: number) => [all[i - 1], all[i + 1]].every((b) => !b || Math.abs(all[i].x - b.x) > all[i].half + b.half + 8)
  return all.filter((a, i) => a.x === a.own || free(i)).map(({ t, name, x }) => ({ t, name, x }))
}

/** Where a key goes from a day of a calendar whose weeks begin on Monday; `weekday` counts from there. */
export function stepOf(key: string, weekday: number): { days?: number; months?: number } | undefined {
  const steps: Record<string, { days?: number; months?: number }> = {
    ArrowLeft: { days: -1 },
    ArrowRight: { days: 1 },
    ArrowUp: { days: -7 },
    ArrowDown: { days: 7 },
    Home: { days: -weekday },
    End: { days: 6 - weekday },
    PageUp: { months: -1 },
    PageDown: { months: 1 },
  }
  return steps[key]
}
