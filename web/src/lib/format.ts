// Small, dependency-free formatting helpers.

/** Every date and time is written in one locale: English words, the day before the month, a 24-hour clock. */
const LOCALE = 'en-GB'

const MINUTE = 60_000
const HOUR = 60 * MINUTE
const DAY = 24 * HOUR

/** How long ago, rounded down ("48 min ago", "yesterday"), then the date. A time ahead reads "in 3 hr". */
export function relativeTime(iso: string | null | undefined, now = Date.now()): string {
  if (!iso) return '—'
  const t = new Date(iso).getTime()
  if (Number.isNaN(t)) return '—'
  if (t > now + 30_000) return ahead(t - now, iso)
  const d = now - t
  if (d < MINUTE) return 'just now'
  if (d < HOUR) return `${Math.floor(d / MINUTE)} min ago`
  if (d < DAY) return `${Math.floor(d / HOUR)} hr ago`
  if (d < 2 * DAY) return 'yesterday'
  if (d < 30 * DAY) return `${Math.floor(d / DAY)} days ago`
  return absoluteDate(iso)
}

/** How long something has held, in one unit rounded down: "48 min", "5 hr", "3 days", "7 months", "2 years". */
export function span(iso: string | null | undefined, now = Date.now()): string {
  const d = iso ? now - new Date(iso).getTime() : NaN
  if (Number.isNaN(d)) return ''
  if (d < MINUTE) return 'just now'
  if (d < HOUR) return `${Math.floor(d / MINUTE)} min`
  if (d < DAY) return `${Math.floor(d / HOUR)} hr`
  const days = Math.floor(d / DAY)
  if (days < 30) return pluralize(days, 'day')
  return days < 365 ? pluralize(Math.min(11, Math.floor(days / 30)), 'month') : pluralize(Math.floor(days / 365), 'year')
}

function ahead(d: number, iso: string): string {
  if (d < HOUR) return `in ${Math.max(1, Math.round(d / MINUTE))} min`
  if (d < DAY) return `in ${Math.round(d / HOUR)} hr`
  if (d < 1.5 * DAY) return 'tomorrow'
  if (d < 30 * DAY) return `in ${Math.round(d / DAY)} days`
  return absoluteDate(iso)
}

/** "29 Dec": a day close enough that its year goes without saying. */
export function shortDate(iso: string): string {
  return new Date(iso).toLocaleDateString(LOCALE, { day: 'numeric', month: 'short' })
}

/** A date alone, "4 Mar 2026"; `timeZone` for a day that is the same everywhere, such as the end of a release's support. */
export function absoluteDate(iso: string, timeZone?: string): string {
  return new Date(iso).toLocaleDateString(LOCALE, { day: 'numeric', month: 'short', year: 'numeric', timeZone })
}

export function absoluteTime(iso: string | null | undefined, { seconds = true } = {}): string {
  if (!iso) return ''
  return new Date(iso).toLocaleString(LOCALE, { dateStyle: 'medium', timeStyle: seconds ? 'medium' : 'short' })
}

// Made once: a log says the time thousands of times, and making a formatter is what costs.
const CLOCK = new Intl.DateTimeFormat(LOCALE, { hour: '2-digit', minute: '2-digit' })
const CLOCK_SECONDS = new Intl.DateTimeFormat(LOCALE, { hour: '2-digit', minute: '2-digit', second: '2-digit' })

export function clockTime(iso: string, { seconds = true } = {}): string {
  const d = new Date(iso)
  if (Number.isNaN(d.getTime())) return ''
  return (seconds ? CLOCK_SECONDS : CLOCK).format(d)
}

/** A day and a time without the year, for an axis or a list of recent moments: "4 Mar, 17:05". */
export function dayTime(iso: string): string {
  return new Date(iso).toLocaleString(LOCALE, { day: 'numeric', month: 'short', hour: '2-digit', minute: '2-digit' })
}

/** The heading of a month in a calendar: "March 2026". */
export function monthYear(iso: string): string {
  return new Date(iso).toLocaleDateString(LOCALE, { month: 'long', year: 'numeric' })
}

/** How long something took, in at most two units: "0.4 s", "2 min 5 s", "1 hr 3 min", "85 days". */
export function duration(ms: number): string {
  if (!Number.isFinite(ms) || ms < 0) return '—'
  if (ms < 10_000) return `${trim(Math.floor(ms / 100) / 10)} s`
  if (ms < MINUTE) return `${Math.floor(ms / 1000)} s`
  if (ms < HOUR) return two(Math.floor(ms / MINUTE), 'min', Math.floor((ms % MINUTE) / 1000), 's')
  if (ms < DAY) return two(Math.floor(ms / HOUR), 'hr', Math.floor((ms % HOUR) / MINUTE), 'min')
  return pluralize(Math.floor(ms / DAY), 'day')
}

const two = (a: number, one: string, b: number, other: string) => (b ? `${a} ${one} ${b} ${other}` : `${a} ${one}`)

/** "api, web and worker". */
export const listed = (names: string[]): string => (names.length < 2 ? names.join('') : `${names.slice(0, -1).join(', ')} and ${names[names.length - 1]}`)

/** A clock that runs while something is under way: "0:42", "12:05", "1:02:05". */
export function stopwatch(ms: number): string {
  const s = Math.max(0, Math.floor(ms / 1000))
  const [h, m] = [Math.floor(s / 3600), Math.floor((s % 3600) / 60)]
  const end = String(s % 60).padStart(2, '0')
  return h > 0 ? `${h}:${String(m).padStart(2, '0')}:${end}` : `${m}:${end}`
}

/** One decimal below ten, none from ten, never ".0". */
function trim(v: number): string {
  const r = Math.round(v * 10) / 10
  return r >= 10 ? String(Math.round(v)) : String(r)
}

const UNITS = ['B', 'KB', 'MB', 'GB', 'TB', 'PB']

/** A size, in steps of 1024: "512 B", "3.5 MB", "65 MB". */
export function bytes(n: number | null | undefined): string {
  if (n == null || !Number.isFinite(n)) return '—'
  let v = n
  let i = 0
  while (v >= 1024 && i < UNITS.length - 1) {
    v /= 1024
    i++
  }
  if (i === 0) return `${Math.round(v)} B`
  if (trim(v) === '1024' && i < UNITS.length - 1) return `1 ${UNITS[i + 1]}`
  return `${trim(v)} ${UNITS[i]}`
}

export function megabytes(mb: number): string {
  return bytes(mb * 1024 * 1024)
}

export function percent(n: number): string {
  if (!Number.isFinite(n)) return '—'
  return n > 0 && n < 0.1 ? '<0.1%' : `${trim(n)}%`
}

/** How many a minute: "12/min", "0.4/min", "<0.1/min". */
export function perMinute(n: number): string {
  if (!Number.isFinite(n)) return '—'
  return n > 0 && n < 0.1 ? '<0.1/min' : `${n < 10 ? trim(n) : count(Math.round(n))}/min`
}

/** A response time: "240 ms", "1.3 s". */
export function latency(ms: number): string {
  if (!Number.isFinite(ms)) return '—'
  if (ms > 0 && ms < 1) return '<1 ms'
  return Math.round(ms) < 1000 ? `${Math.round(ms)} ms` : `${trim(ms / 1000)} s`
}

/** CPU in cores, two decimals while that says anything: "0.04 vCPU", "1.5 vCPU". */
export function cores(v: number): string {
  if (!Number.isFinite(v)) return '—'
  if (v > 0 && v < 0.01) return '<0.01 vCPU'
  return `${v < 1 ? Math.round(v * 100) / 100 : trim(v)} vCPU`
}

/** A number in full: "14,310". */
export function count(n: number): string {
  return Number.isFinite(n) ? n.toLocaleString(LOCALE) : '—'
}

/** A number where there is little room: "6.3k". */
export function short(n: number): string {
  if (!Number.isFinite(n)) return '—'
  if (Math.abs(n) < 1000) return trim(n)
  if (Math.abs(n) < 999_500) return `${trim(n / 1000)}k`
  return Math.abs(n) < 999_500_000 ? `${trim(n / 1_000_000)}M` : `${trim(n / 1_000_000_000)}B`
}

/** A number with as many decimals as its neighbours on an axis have: "1.0" over "0.5". */
export const fixed = (v: number, decimals: number): string => v.toFixed(decimals)

/** A coordinate in an SVG path: a tenth of a pixel is as fine as anyone sees. */
export const px = (v: number): number => Math.round(v * 10) / 10

export function shortSha(sha: string | undefined): string {
  return sha ? sha.slice(0, 7) : ''
}

export function pluralize(n: number, one: string, many = `${one}s`): string {
  return `${count(n)} ${n === 1 ? one : many}`
}

/** Services by name, or how many: "api", "api and web", "api, web and worker", "5 services". */
export const who = (names: readonly string[]): string =>
  names.length > 3 ? pluralize(names.length, 'service') : [names.slice(0, -1).join(', '), names.at(-1)].filter(Boolean).join(' and ')

/**
 * An error a remote server sent back, readable in a line: its markup (an HTML error page) taken out,
 * its whitespace folded, and cut at a length that fits beside a dot.
 */
export function plainError(text: string, max = 160): string {
  // An HTML error page says what matters before its markup ("405 Method Not Allowed: <html>…").
  const page = text.search(/<(!doctype|html|head|body)\b/i)
  if (page > 0) text = text.slice(0, page).replace(/[\s:;,-]+$/, '')
  const plain = text
    .replace(/<(script|style)[\s\S]*?<\/\1>/gi, ' ')
    .replace(/<[^>]*>/g, ' ')
    .replace(/&[a-z]+;/gi, ' ')
    .replace(/\s+/g, ' ')
    .trim()
  return plain.length > max ? plain.slice(0, max - 1).trimEnd() + '…' : plain
}

/** With a capital at its start. A message that may begin with somebody's name goes through sentence.ts instead. */
export const capital = (s: string): string => s.charAt(0).toUpperCase() + s.slice(1)

/** "Today", "Yesterday", or the date: the heading of a day in a list of events. */
export function dayLabel(iso: string, now: number = Date.now()): string {
  const day = new Date(iso)
  day.setHours(0, 0, 0, 0)
  const today = new Date(now)
  today.setHours(0, 0, 0, 0)
  const diff = Math.round((today.getTime() - day.getTime()) / DAY)
  if (diff === 0) return 'Today'
  if (diff === 1) return 'Yesterday'
  return day.toLocaleDateString(LOCALE, { day: 'numeric', month: 'short', ...(day.getFullYear() === today.getFullYear() ? {} : { year: 'numeric' }) })
}

/** A day inside a sentence: "today", "yesterday", "12 December", "4 March 2025". */
export function dayInWords(iso: string, now: number = Date.now()): string {
  const label = dayLabel(iso, now)
  if (label === 'Today' || label === 'Yesterday') return label.toLowerCase()
  const day = new Date(iso)
  return day.toLocaleDateString(LOCALE, { day: 'numeric', month: 'long', ...(day.getFullYear() === new Date(now).getFullYear() ? {} : { year: 'numeric' }) })
}

/** When something happened, after what happened: "at 14:02", "yesterday at 14:02", "on 12 December at 14:02". */
export function atTime(iso: string, now: number = Date.now(), about = false): string {
  const day = dayInWords(iso, now)
  const time = `${about ? 'around' : 'at'}\u00a0${clockTime(iso, { seconds: false })}`
  return day === 'today' ? time : `${day === 'yesterday' ? day : `on ${day}`} ${time}`
}

/** The spans a chart or a list can show, and what they are called: on a control, and in a sentence. */
export const RANGES = [
  { hours: 1, label: '1 hr', name: 'Last hour' },
  { hours: 6, label: '6 hr', name: 'Last 6 hours' },
  { hours: 24, label: '24 hr', name: 'Last 24 hours' },
  { hours: 168, label: '7 days', name: 'Last 7 days' },
] as const
