import { clockTime, dayInWords } from './format'

/** What a cron job that is a request can do (RequestMethods in internal/model/config.go). */
export const REQUEST_METHODS = ['GET', 'POST', 'PUT', 'PATCH', 'DELETE'] as const
export type RequestMethod = (typeof REQUEST_METHODS)[number]

/** Common schedules, offered wherever a cron schedule is set. Schedules are in UTC. */
export const CRON_PRESETS = [
  ['Every 15 minutes', '*/15 * * * *'],
  ['Hourly', '0 * * * *'],
  ['Daily at 03:00', '0 3 * * *'],
  ['Weekly', '0 3 * * 1'],
] as const

const MONTHS = ['jan', 'feb', 'mar', 'apr', 'may', 'jun', 'jul', 'aug', 'sep', 'oct', 'nov', 'dec']
const DAYS = ['sun', 'mon', 'tue', 'wed', 'thu', 'fri', 'sat']
/** Minute, hour, day, month, weekday: the numbers each takes, and the names that stand for them. */
const FIELDS: Array<{ min: number; max: number; names?: string[] }> = [
  { min: 0, max: 59 },
  { min: 0, max: 23 },
  { min: 1, max: 31 },
  { min: 1, max: 12, names: MONTHS },
  { min: 0, max: 6, names: DAYS },
]

interface Allowed {
  at: Set<number>
  /** The field says nothing: * or ?. */
  any: boolean
}

/** What one field allows, read as the server reads it (robfig/cron); undefined when it cannot be read. */
function allowed(field: string, { min, max, names }: (typeof FIELDS)[number]): Allowed | undefined {
  const at = new Set<number>()
  let any = false
  const number = (text: string) => {
    const name = names?.indexOf(text) ?? -1
    return name >= 0 ? name + min : /^\d+$/.test(text) ? Number(text) : NaN
  }
  for (const part of field.split(',')) {
    const [range, every, more] = part.split('/')
    const star = range === '*' || range === '?'
    const [first, last, extra] = range.split('-')
    const from = star ? min : number(first)
    const to = star || (last === undefined && every !== undefined) ? max : number(last ?? first)
    const step = every === undefined ? 1 : /^\d+$/.test(every) ? Number(every) : NaN
    if (more !== undefined || extra !== undefined || !(from >= min && to <= max && from <= to && step > 0)) return undefined
    for (let n = from; n <= to; n += step) at.add(n)
    any ||= star && step === 1
  }
  return { at, any }
}

const WEEKDAYS = ['Sundays', 'Mondays', 'Tuesdays', 'Wednesdays', 'Thursdays', 'Fridays', 'Saturdays']
const only = (f: Allowed) => (f.at.size === 1 ? [...f.at][0] : undefined)
const clock = (n: number) => String(n).padStart(2, '0')

/** "every 15", when that many go evenly into the whole and it begins at 0. */
function every(f: Allowed, whole: number): number | undefined {
  const step = whole / f.at.size
  return f.at.size > 1 && Number.isInteger(step) && [...f.at].every((n) => n % step === 0) ? step : undefined
}

/** A schedule as people say it: "every 15 minutes", "Mondays at 03:00 UTC". One that has no short words is the expression itself. */
export function describeSchedule(expr: string): string {
  const itself = `${expr.trim()} UTC`
  const schedule = read(expr)
  if (!schedule) return expr.trim()
  const [minutes, hours, days, months, weekdays] = schedule
  if (!months.any) return itself
  const minute = only(minutes)
  const hour = only(hours)
  if (days.any && weekdays.any && hour === undefined) {
    const step = every(minutes, 60)
    if (hours.any && step) return step === 1 ? 'every minute' : `every ${step} minutes`
    const between = every(hours, 24)
    if (minute === undefined || !between) return itself
    if (between === 1) return minute ? `hourly at :${clock(minute)}` : 'hourly'
    return minute ? itself : `every ${between} hours`
  }
  if (minute === undefined || hour === undefined) return itself
  const at = `at ${clock(hour)}:${clock(minute)} UTC`
  const weekday = only(weekdays)
  const day = only(days)
  if (days.any && weekdays.any) return `daily ${at}`
  if (days.any && weekday !== undefined) return `${WEEKDAYS[weekday]} ${at}`
  if (days.any && [...weekdays.at].sort().join() === '1,2,3,4,5') return `weekdays ${at}`
  if (weekdays.any && day !== undefined) return `on day ${day} of the month ${at}`
  return itself
}

/** The words the server takes for a schedule, written as it takes them. */
const WORDS: Record<string, string> = {
  '@hourly': '0 * * * *',
  '@daily': '0 0 * * *',
  '@midnight': '0 0 * * *',
  '@weekly': '0 0 * * 0',
  '@monthly': '0 0 1 * *',
  '@yearly': '0 0 1 1 *',
  '@annually': '0 0 1 1 *',
}

/** The five fields of an expression; undefined for one that has others, or a mistake in one. */
function read(expr: string): Allowed[] | undefined {
  const text = expr.trim()
  const fields = (WORDS[text] ?? text).toLowerCase().split(/\s+/)
  if (fields.length !== FIELDS.length) return undefined
  const all = fields.map((f, i) => allowed(f, FIELDS[i]))
  return all.every((f) => f !== undefined) ? all : undefined
}

/** Whether an expression can be a schedule. Those only the server reads ("@every 90m") are left to it. */
export const isSchedule = (expr: string): boolean => /^(@|(CRON_)?TZ=)/.test(expr.trim()) || !!read(expr)

/** When a schedule runs next, by UTC; undefined when that is never, or not known here. */
export function nextRun(expr: string, after: Date): Date | undefined {
  const schedule = read(expr)
  if (!schedule) return undefined
  const [minutes, hours, days, months, weekdays] = schedule
  const t = new Date(after)
  t.setUTCSeconds(0, 0)
  t.setUTCMinutes(t.getUTCMinutes() + 1)
  // The rarest day there is, a 29 February on a weekday, comes back within 28 years.
  const until = t.getUTCFullYear() + 29
  while (t.getUTCFullYear() < until) {
    const day = days.at.has(t.getUTCDate())
    const weekday = weekdays.at.has(t.getUTCDay())
    if (!months.at.has(t.getUTCMonth() + 1)) t.setUTCMonth(t.getUTCMonth() + 1, 1)
    // A day and a weekday both named: either will do.
    else if (days.any || weekdays.any ? !(day && weekday) : !(day || weekday)) t.setUTCDate(t.getUTCDate() + 1)
    else if (!hours.at.has(t.getUTCHours())) {
      t.setUTCHours(t.getUTCHours() + 1, 0)
      continue
    } else if (!minutes.at.has(t.getUTCMinutes())) {
      t.setUTCMinutes(t.getUTCMinutes() + 1)
      continue
    } else return t
    t.setUTCHours(0, 0)
  }
  return undefined
}

/** "at 06:17", "tomorrow at 06:17", "on 4 January at 06:17", in the time of whoever reads it. */
export function ahead(at: Date, now: number): string {
  const iso = at.toISOString()
  const clock = clockTime(iso, { seconds: false })
  const midnight = new Date(now).setHours(24, 0, 0, 0)
  if (at.getTime() < midnight) return `at ${clock}`
  if (at.getTime() < new Date(midnight).setHours(24, 0, 0, 0)) return `tomorrow at ${clock}`
  return `on ${dayInWords(iso, now)} at ${clock}`
}

/** The next two times a schedule runs: "Next at 18:00, then tomorrow at 06:00, in your time." */
export function nextRuns(expr: string, now: number): string | undefined {
  const first = nextRun(expr, new Date(now))
  const second = first && nextRun(expr, first)
  return first && `Next ${ahead(first, now)}${second ? `, then ${ahead(second, now)}` : ''}, in your time.`
}
