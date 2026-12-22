import { CRON_PRESETS } from '@/lib/cron'

export interface Schedule {
  cron: string
  /** As people say it: "Daily at 09:30". An expression of their own is its own name. */
  name: string
}

const DAYS = ['sun', 'mon', 'tue', 'wed', 'thu', 'fri', 'sat']
const DAY_NAMES = ['Sundays', 'Mondays', 'Tuesdays', 'Wednesdays', 'Thursdays', 'Fridays', 'Saturdays']
const NICKNAMES: Record<string, string> = { '@hourly': '0 * * * *', '@daily': '0 0 * * *', '@midnight': '0 0 * * *', '@weekly': '0 0 * * 0', '@monthly': '0 0 1 * *', '@yearly': '0 0 1 1 *' }

/** A schedule in words or in cron's own five fields: "every 5 minutes", "weekdays at 9", "30 2 * * *". */
export function readSchedule(text: string): Schedule | null {
  const t = text.trim().toLowerCase().replace(/\s+/g, ' ')
  if (NICKNAMES[t]) return { cron: NICKNAMES[t], name: t }
  if (isCron(t)) return { cron: t, name: t }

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
  const at = `${String(hour).padStart(2, '0')}:${String(minute).padStart(2, '0')}`
  const on = (days: string, name: string): Schedule => ({ cron: `${minute} ${hour} ${days}`, name: `${name} at ${at}` })
  const when = rest.replace(/\b(?:every|each|on|the|at|utc)\b/g, ' ').replace(/\s+/g, ' ').trim()
  if (!when ? time.said : /^(?:day|daily|night|nightly|morning|evening)$/.test(when)) return on('* * *', 'Daily')
  if (/^(?:weekdays?|work ?days?|monday (?:to|-) friday)$/.test(when)) return on('* * 1-5', 'Weekdays')
  if (/^weekends?$/.test(when)) return on('* * 6,0', 'Weekends')
  if (/^(?:week|weekly)$/.test(when)) return on('* * 1', 'Mondays')
  const dayOfMonth = /^(\d{1,2})(?:st|nd|rd|th)?(?: of)?(?: month)?$/.exec(when)
  if (/^(?:month|monthly|first(?: day)?(?: of)?(?: month)?)$/.test(when)) return on('1 * *', 'Monthly on the 1st')
  if (dayOfMonth && Number(dayOfMonth[1]) >= 1 && Number(dayOfMonth[1]) <= 28) return on(`${Number(dayOfMonth[1])} * *`, `Monthly on the ${ordinal(Number(dayOfMonth[1]))}`)
  const day = DAYS.findIndex((d) => when.startsWith(d) && /^[a-z]+$/.test(when))
  return day < 0 ? null : on(`* * ${day}`, DAY_NAMES[day])
}

const HOURLY: Schedule = { cron: '0 * * * *', name: 'Hourly' }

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

const RANGES = [
  [0, 59],
  [0, 23],
  [1, 31],
  [1, 12],
  [0, 6],
]
const MONTHS = ['jan', 'feb', 'mar', 'apr', 'may', 'jun', 'jul', 'aug', 'sep', 'oct', 'nov', 'dec']
/** What may stand for a number, by field. */
const NAMES = [[], [], [], MONTHS, DAYS]

/** Five fields as cron reads them: *, 5, 1-5, 1,15, and steps of these. */
function isCron(t: string): boolean {
  const fields = t.split(' ')
  return (
    fields.length === 5 &&
    fields.every((field, i) =>
      field.split(',').every((part) => {
        const m = /^(\*|\w+)(?:-(\w+))?(?:\/(\d+))?$/.exec(part)
        if (!m || m[3] === '0') return false
        return [m[1], m[2]].every((v) => v === undefined || v === '*' || NAMES[i].includes(v) || (/^\d+$/.test(v) && Number(v) >= RANGES[i][0] && Number(v) <= RANGES[i][1]))
      }),
    )
  )
}

/** A schedule that names an hour, said in the time of the person's own clock; none when that is UTC's. */
export function localTime({ cron }: Schedule, now = new Date()): string | undefined {
  const [minute, hour] = cron.split(' ')
  if (!/^\d+$/.test(minute) || !/^\d+$/.test(hour) || now.getTimezoneOffset() === 0) return undefined
  const local = (Number(hour) * 60 + Number(minute) - now.getTimezoneOffset() + 1440) % 1440
  return `${String(Math.floor(local / 60)).padStart(2, '0')}:${String(local % 60).padStart(2, '0')}`
}

/** The schedules offered before anything is typed, as in a service's Settings; "Weekly" by its day and hour. */
export const PRESETS: Schedule[] = CRON_PRESETS.map(([name, cron]) => readSchedule(name) ?? { name, cron })
