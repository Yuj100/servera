// Backup schedules. A schedule is a cron expression in UTC; the presets cover what most people want,
// and any other expression is still accepted as "custom".
import { clockTime } from './format'

export const SCHEDULE_PRESETS = [
  { id: 'daily', label: 'Every day', cron: '17 3 * * *' },
  { id: 'six-hours', label: 'Every 6 hours', cron: '17 */6 * * *' },
  { id: 'hourly', label: 'Every hour', cron: '17 * * * *' },
  { id: 'off', label: 'Off', cron: '' },
] as const

export type SchedulePreset = (typeof SCHEDULE_PRESETS)[number]['id'] | 'custom'

export function presetOf(cron: string | undefined): SchedulePreset {
  return SCHEDULE_PRESETS.find((p) => p.cron === (cron ?? '').trim())?.id ?? 'custom'
}

/** "every day", "every hour", or the expression itself. */
export function describeSchedule(cron: string | undefined): string {
  const p = SCHEDULE_PRESETS.find((x) => x.cron === (cron ?? '').trim())
  return p ? p.label.toLowerCase() : `on ${cron}`
}

/**
 * How much data losing the server can cost, in words: what the person needs to know about their
 * backups. pitr: Postgres archives its WAL continuously; offsite: copies leave the server.
 */
export function lossIfServerLost(cron: string | undefined, pitr: boolean, offsite: boolean): string {
  if (!offsite) return 'everything: the backups are on this server too. An owner can keep copies elsewhere under Settings → Backups.'
  if (pitr) return 'about the last minute of writes (every change leaves the server within a minute).'
  switch (presetOf(cron)) {
    case 'hourly':
      return 'up to an hour of writes.'
    case 'six-hours':
      return 'up to 6 hours of writes.'
    case 'daily':
      return 'up to a day of writes.'
    case 'off':
      return 'everything since the last manual backup: no backups are scheduled.'
    default:
      return 'the writes since the last scheduled backup.'
  }
}

/** "Every day at 06:17" in the time of whoever reads it, "Every 6 hours", "On 0 3 * * 1". */
export function scheduleWords(cron: string | undefined, now = Date.now()): string {
  const id = presetOf(cron)
  if (id === 'custom') return `On ${cron?.trim()}`
  const label = SCHEDULE_PRESETS.find((p) => p.id === id)!.label
  const at = id === 'daily' ? nextRun(cron, now) : null
  return at ? `${label} at ${clockTime(new Date(at).toISOString(), { seconds: false })}` : label
}

const ALIASES: Record<string, string> = {
  '@hourly': '0 * * * *',
  '@daily': '0 0 * * *',
  '@midnight': '0 0 * * *',
  '@weekly': '0 0 * * 0',
  '@monthly': '0 0 1 * *',
  '@yearly': '0 0 1 1 *',
  '@annually': '0 0 1 1 *',
}
const MONTHS = ['jan', 'feb', 'mar', 'apr', 'may', 'jun', 'jul', 'aug', 'sep', 'oct', 'nov', 'dec']
const WEEKDAYS = ['sun', 'mon', 'tue', 'wed', 'thu', 'fri', 'sat']

/** The numbers a field of a cron expression names, in order; null when it cannot be read. */
function values(text: string, min: number, max: number, names: string[] = []): number[] | null {
  const out = new Set<number>()
  const num = (s: string) => {
    const i = names.indexOf(s)
    return i >= 0 ? i + min : /^\d+$/.test(s) ? Number(s) : NaN
  }
  for (const part of text.toLowerCase().split(',')) {
    const [range, step, extra] = part.split('/')
    const by = step === undefined ? 1 : Number(step)
    if (extra !== undefined || !(by >= 1)) return null
    let from = min
    let to = max
    if (range !== '*' && range !== '?') {
      const [a, b] = range.split('-')
      from = num(a)
      to = b !== undefined ? num(b) : step !== undefined ? max : from
    }
    if (!(from >= min && from <= to && to <= max)) return null
    for (let v = from; v <= to; v += by) out.add(v)
  }
  return [...out].sort((a, b) => a - b)
}

/** When a schedule runs next after `from`, in ms; null when it never does or cannot be read. */
export function nextRun(cron: string | undefined, from: number): number | null {
  const text = (cron ?? '').trim()
  const fields = (ALIASES[text.toLowerCase()] ?? text).split(/\s+/)
  if (fields.length !== 5) return null
  const minutes = values(fields[0], 0, 59)
  const hours = values(fields[1], 0, 23)
  const days = values(fields[2], 1, 31)
  const months = values(fields[3], 1, 12, MONTHS)
  const weekdays = values(fields[4], 0, 6, WEEKDAYS)
  if (!minutes || !hours || !days || !months || !weekdays) return null
  // With both a day of the month and a weekday given, either will do.
  const anyDay = /^[*?]/.test(fields[2])
  const anyWeekday = /^[*?]/.test(fields[4])
  const start = new Date(from)
  for (let i = 0; i <= 366 * 4; i++) {
    const day = new Date(Date.UTC(start.getUTCFullYear(), start.getUTCMonth(), start.getUTCDate() + i))
    if (!months.includes(day.getUTCMonth() + 1)) continue
    const inMonth = days.includes(day.getUTCDate())
    const inWeek = weekdays.includes(day.getUTCDay())
    if (!(anyDay || anyWeekday ? inMonth && inWeek : inMonth || inWeek)) continue
    for (const h of hours) {
      for (const m of minutes) {
        const t = day.getTime() + (h * 60 + m) * 60_000
        if (t > from) return t
      }
    }
  }
  return null
}
