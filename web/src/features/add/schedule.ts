import { CRON_PRESETS, isSchedule } from '@/lib/cron'

export interface Schedule {
  cron: string
  /** As people say it: "Daily at 09:30". An expression of their own is its own name. */
  name: string
  /** Its hour is UTC's, and not the person's own. */
  utc?: boolean
}

const DAYS = ['Sundays', 'Mondays', 'Tuesdays', 'Wednesdays', 'Thursdays', 'Fridays', 'Saturdays']
const NICKNAMES: Record<string, string> = { '@hourly': '0 * * * *', '@daily': '0 0 * * *', '@midnight': '0 0 * * *', '@weekly': '0 0 * * 0', '@monthly': '0 0 1 * *', '@yearly': '0 0 1 1 *' }

/**
 * A schedule in words or in cron's own five fields: "every 5 minutes", "weekdays at 9", "30 2 * * *".
 * The server runs schedules in UTC; an hour in words is the person's own, unless they say UTC.
 */
export function readSchedule(text: string, now = new Date()): Schedule | null {
  const t = text.trim().toLowerCase().replace(/\s+/g, ' ')
  if (NICKNAMES[t]) return written(NICKNAMES[t], t)
  if (t.split(' ').length === 5 && isSchedule(t)) return written(t, t)

  const every = /^(?:every |each )?(\d+) ?(m|mins?|minutes?|h|hrs?|hours?)$/.exec(t)
  if (every) {
    const n = Number(every[1])
    const minutes = every[2].startsWith('m')
    // A step that does not divide the hour or the day would start again uneven.
    if (n < 1 || (minutes ? 60 : 24) % n) return null
    if (n === 1) return minutes ? { cron: '* * * * *', name: 'Every minute' } : HOURLY
    if (minutes && n === 60) return HOURLY
    return minutes ? { cron: `*/${n} * * * *`, name: `Every ${n} minutes` } : { cron: `0 ${n === 24 ? '0' : `*/${n}`} * * *`, name: `Every ${n} hours` }
  }
  if (/^(?:every )?minute(?:ly)?$/.test(t)) return { cron: '* * * * *', name: 'Every minute' }
  if (/^(?:hourly|every hour|each hour)$/.test(t)) return HOURLY
  if (/^(?:every )?(?:half(?: an)? hour|30 minutes)$/.test(t)) return { cron: '*/30 * * * *', name: 'Every 30 minutes' }

  const time = readTime(t)
  if (!time) return null
  const { hour, minute, rest } = time
  const on = (days: Days, name: string): Schedule => {
    /** The same moment by a clock that is this many minutes ahead. */
    const ahead = (by: number) => {
      const all = hour * 60 + minute + by
      const over = Math.floor(all / 1440)
      const then = later(days, over)
      return then && `${(all - over * 1440) % 60} ${Math.floor((all - over * 1440) / 60)} ${then}`
    }
    // The 1st may begin on the last day of UTC's month, which cron cannot say: then it is UTC's 1st.
    const own = /\butc\b/.test(t) ? undefined : ahead(now.getTimezoneOffset())
    return { cron: own ?? ahead(0)!, name: `${name} at ${clock(hour, minute)}`, ...(!own && { utc: true }) }
  }
  const when = rest.replace(/\b(?:every|each|on|the|at|utc)\b/g, ' ').replace(/\s+/g, ' ').trim()
  if (!when ? time.said : /^(?:day|daily|night|nightly|morning|evening)$/.test(when)) return on({}, 'Daily')
  if (/^(?:weekdays?|work ?days?|monday (?:to|-) friday)$/.test(when)) return on({ weekdays: [1, 2, 3, 4, 5] }, 'Weekdays')
  if (/^weekends?$/.test(when)) return on({ weekdays: [6, 0] }, 'Weekends')
  if (/^(?:week|weekly)$/.test(when)) return on({ weekdays: [1] }, 'Mondays')
  const dayOfMonth = /^(\d{1,2})(?:st|nd|rd|th)?(?: of)?(?: month)?$/.exec(when)
  if (/^(?:month|monthly|first(?: day)?(?: of)?(?: month)?)$/.test(when)) return on({ day: 1 }, 'Monthly on the 1st')
  if (dayOfMonth && Number(dayOfMonth[1]) >= 1 && Number(dayOfMonth[1]) <= 28) return on({ day: Number(dayOfMonth[1]) }, `Monthly on the ${ordinal(Number(dayOfMonth[1]))}`)
  // "mon", "tues", "fridays"; but "mongo" is no day.
  const day = when.length < 3 ? -1 : DAYS.findIndex((d) => d.toLowerCase().startsWith(when.replace(/s$/, '')))
  return day < 0 ? null : on({ weekdays: [day] }, DAYS[day])
}

const HOURLY: Schedule = { cron: '0 * * * *', name: 'Hourly' }

/** What is written for cron; whose hour it is matters only when it names one. */
const written = (cron: string, name: string): Schedule => ({ cron, name, ...(cron.split(' ')[1] !== '*' && { utc: true }) })

const clock = (hour: number, minute: number) => `${String(hour).padStart(2, '0')}:${String(minute).padStart(2, '0')}`

/** The days a schedule runs on: some of the week, one of the month, or all. */
type Days = { weekdays?: number[]; day?: number }

/** Cron's last three fields for the days that are `n` later; none when they are not the same days of every month. */
function later({ weekdays, day }: Days, n: number): string | undefined {
  if (day) return n === 0 || (day + n >= 1 && day + n <= 28) ? `${day + n} * *` : undefined
  if (!weekdays) return '* * *'
  const moved = weekdays.map((d) => (d + n + 7) % 7)
  return `* * ${moved.length > 2 ? `${moved[0]}-${moved[moved.length - 1]}` : moved.join()}`
}

/** The time in a text, and the text without it. Nothing said is the night, when little else runs. */
function readTime(t: string): { hour: number; minute: number; rest: string; said: boolean } | null {
  const word = /\b(?:at )?(noon|midnight)\b/.exec(t)
  if (word) return { hour: word[1] === 'noon' ? 12 : 0, minute: 0, rest: t.replace(word[0], ' '), said: true }
  const m = /(?:\bat |^)(\d{1,2})(?:[:.](\d{2}))? ?(am|pm)?(?= |$)/.exec(t) ?? /(?: )(\d{1,2})(?:[:.](\d{2}) ?(am|pm)?| ?(am|pm))(?= |$)/.exec(t)
  if (!m) return { hour: 3, minute: 0, rest: t, said: false }
  const half = m[3] ?? m[4]
  let hour = Number(m[1])
  if (half && (hour < 1 || hour > 12)) return null
  if (half) hour = (hour % 12) + (half === 'pm' ? 12 : 0)
  const minute = Number(m[2] ?? 0)
  return hour > 23 || minute > 59 ? null : { hour, minute, rest: t.replace(m[0], ' '), said: true }
}

const ordinal = (n: number) => `${n}${n % 10 === 1 && n !== 11 ? 'st' : n % 10 === 2 && n !== 12 ? 'nd' : n % 10 === 3 && n !== 13 ? 'rd' : 'th'}`

/** A schedule that names an hour, said in the time of the person's own clock; none when that is UTC's. */
export function localTime({ cron }: Schedule, now = new Date()): string | undefined {
  const [minute, hour] = cron.split(' ')
  if (!/^\d+$/.test(minute) || !/^\d+$/.test(hour) || now.getTimezoneOffset() === 0) return undefined
  const local = (Number(hour) * 60 + Number(minute) - now.getTimezoneOffset() + 1440) % 1440
  return clock(Math.floor(local / 60), local % 60)
}

/** The schedules offered before anything is typed: those of a service's Settings, at that hour of the person's own clock. */
export const presets = (now?: Date): Schedule[] => CRON_PRESETS.map(([name, cron]) => readSchedule(name, now) ?? { name, cron })
