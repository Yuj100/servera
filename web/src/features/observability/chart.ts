import { clockTime, count, fixed, short, shortDate } from '@/lib/format'

/** As many lines as have a colour of their own (index.css, --series-1…8). */
export const COLORS = 8

/**
 * The colour of a line by its fixed slot: it follows what the line is, not its place in one chart.
 * Beyond the eighth, colours would repeat, so the rest are a quiet grey. A line that needs no telling
 * apart, with a slot below zero, has the text's colour.
 */
export const seriesColor = (slot: number): string =>
  slot < 0 ? 'var(--fg)' : slot < COLORS ? `var(--series-${slot + 1})` : 'color-mix(in oklab, var(--fg-subtle) 40%, transparent)'

/**
 * The services that have a colour, each in its slot: the first ones by their place in the project. One
 * of the others that is chosen takes the slot of the last that is not, whose lines are not drawn then.
 */
export function slotsOf(services: string[], chosen: string[]): Map<string, number> {
  const slots = services.slice(0, COLORS)
  for (const id of chosen) {
    if (slots.includes(id) || !services.includes(id)) continue
    const last = slots.findLastIndex((s) => !chosen.includes(s))
    if (last >= 0) slots[last] = id
  }
  return new Map(slots.map((id, i) => [id, i]))
}

/** What an axis counts, which decides how it steps and what it is called. */
export type Unit = 'count' | 'percent' | 'bytes' | 'ms'

export interface Axis {
  top: number
  ticks: Array<{ at: number; label: string }>
}

/** No more spaces between the lines of a grid than this. */
const MOST = 5
const NICE = [1, 2, 2.5, 5, 10]

/** The least an axis reaches, so that next to nothing never looks like a mountain. */
const LEAST: Record<Unit, number> = { count: 4, percent: 5, bytes: 1024, ms: 10 }

/** The roundest step that reaches a height in a few of them. */
function stepOf(max: number, whole: boolean): number {
  const raw = Math.max(max / MOST, whole ? 1 : 0)
  const mag = 10 ** Math.floor(Math.log10(raw))
  // A hair of tolerance: 0.6 / 3 is a little more than 0.2. And 25 is round, 2.5 is not.
  return NICE.map((n) => n * mag).find((s) => s >= raw * (1 - 1e-9) && (Number.isInteger(s) || (!whole && s !== 2.5 * mag)))!
}

/** How many decimals tell the steps of an axis apart. */
function decimalsOf(step: number): number {
  for (let d = 0; d < 6; d++) if (Math.abs(step * 10 ** d - Math.round(step * 10 ** d)) < 1e-6) return d
  return 6
}

/** What the values of an axis are called, and from a thousand on, and from a thousand of those. */
const NAMES: Record<Unit, string[]> = { count: [''], percent: ['%'], bytes: [' B', ' KB', ' MB', ' GB', ' TB', ' PB'], ms: [' ms', ' s'] }

/**
 * The y axis for values up to `max`: it begins at zero, steps by round numbers in the unit it is read
 * in (20, 40, 60 MB), and says that unit once, at its top.
 */
export function axisOf(max: number, unit: Unit): Axis {
  const reach = Math.max(max, LEAST[unit])
  const names = NAMES[unit]
  let size = 1
  let i = 0
  let step = stepOf(reach, unit === 'count')
  const stepsNow = () => Math.max(1, Math.ceil(reach / size / step - 1e-9))
  // An axis that would reach 1,000 MB is one of gigabytes, and one of 1,000 ms one of seconds.
  while (i < names.length - 1 && step * stepsNow() >= 1000) {
    size *= unit === 'bytes' ? 1024 : 1000
    i++
    step = stepOf(reach / size, false)
  }
  const steps = stepsNow()
  const decimals = decimalsOf(step)
  const word = (v: number) => (decimals && v ? fixed(v, decimals) : unit === 'count' && step * steps >= 10_000 ? short(v) : count(v))
  return {
    top: steps * step * size,
    ticks: Array.from({ length: steps + 1 }, (_, n) => ({ at: n * step * size, label: word(n * step) + (n === steps ? names[i] : '') })),
  }
}

/** The stretches of a line that were measured without a break, by their first and last step. */
export function runs(values: Array<number | null>): Array<[number, number]> {
  const out: Array<[number, number]> = []
  values.forEach((v, i) => {
    if (v == null) return
    const last = out.at(-1)
    if (last && last[1] === i - 1) last[1] = i
    else out.push([i, i])
  })
  return out
}

/** The step nearest to a moment among those where something was measured. */
export function nearest(times: number[], at: number, measured: (i: number) => boolean): number | null {
  let best: number | null = null
  times.forEach((t, i) => {
    if ((best === null || Math.abs(t - at) < Math.abs(times[best] - at)) && measured(i)) best = i
  })
  return best
}

/** The step a moment falls into, for a chart that is not the one pointed at. */
export function stepAt(times: number[], at: number, step: number): number | null {
  const i = times.findLastIndex((t) => t <= at)
  return i >= 0 && at < times[i] + step ? i : null
}

/** How long one value covers, in milliseconds, from the server's words for it: "1m0s", "1h0m0s". */
export function stepMs(text: string): number {
  let ms = 0
  for (const [, n, unit] of text.matchAll(/(\d+(?:\.\d+)?)(h|ms|m|s)/g)) ms += Number(n) * { h: 3_600_000, m: 60_000, s: 1000, ms: 1 }[unit]!
  return ms
}

/** What a count of each step is counted over: "per minute", "per 5 min". */
export function perStep(ms: number): string {
  const min = Math.round(ms / 60_000)
  if (min <= 1) return 'per minute'
  return min === 60 ? 'per hour' : `per ${min} min`
}

/**
 * What is counted over a step (requests, bytes sent) is only known once the step is over: the one
 * that is still running would always look like a fall.
 */
export function finished(values: Array<number | null>): Array<number | null> {
  return values.length ? [...values.slice(0, -1), null] : values
}

/** What a step is called where its values are said: "14:05", "14:05 – 14:10", "20 Dec, 23:00 – 00:00". */
export function stepName(at: number, step: number, now = Date.now()): string {
  const clock = (t: number) => clockTime(new Date(t).toISOString(), { seconds: false })
  const day = new Date(at).toDateString() === new Date(now).toDateString() ? '' : `${shortDate(new Date(at).toISOString())}, `
  return day + clock(at) + (step > 60_000 ? ` – ${clock(at + step)}` : '')
}
