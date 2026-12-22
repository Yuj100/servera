// Small, dependency-free formatting helpers.

/** Every date and time is written in one locale: English words, the day before the month, a 24-hour clock. */
const LOCALE = 'en-GB'

const rtf = new Intl.RelativeTimeFormat(LOCALE, { numeric: 'auto', style: 'short' })

export function relativeTime(iso: string | null | undefined, now = Date.now()): string {
  if (!iso) return '—'
  const t = new Date(iso).getTime()
  if (Number.isNaN(t)) return '—'
  const diff = Math.round((t - now) / 1000)
  const abs = Math.abs(diff)
  if (abs < 10) return 'just now'
  if (abs < 60) return rtf.format(diff, 'second')
  if (abs < 3600) return rtf.format(Math.round(diff / 60), 'minute')
  if (abs < 86400) return rtf.format(Math.round(diff / 3600), 'hour')
  if (abs < 86400 * 30) return rtf.format(Math.round(diff / 86400), 'day')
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

export function clockTime(iso: string, { seconds = true } = {}): string {
  const d = new Date(iso)
  if (Number.isNaN(d.getTime())) return ''
  return d.toLocaleTimeString(LOCALE, { hour: '2-digit', minute: '2-digit', ...(seconds && { second: '2-digit' }) })
}

/** A day and a time without the year, for an axis or a list of recent moments: "4 Mar, 17:05". */
export function dayTime(iso: string): string {
  return new Date(iso).toLocaleString(LOCALE, { day: 'numeric', month: 'short', hour: '2-digit', minute: '2-digit' })
}

/** A day alone, its width steady in a column: "04 Mar". */
export function dayMonth(iso: string): string {
  const d = new Date(iso)
  if (Number.isNaN(d.getTime())) return ''
  return d.toLocaleDateString(LOCALE, { day: '2-digit', month: 'short' })
}

/** The heading of a month in a calendar: "March 2026". */
export function monthYear(iso: string): string {
  return new Date(iso).toLocaleDateString(LOCALE, { month: 'long', year: 'numeric' })
}

export function duration(ms: number): string {
  if (!Number.isFinite(ms) || ms < 0) return '—'
  const s = Math.round(ms / 1000)
  if (s < 60) return `${s}s`
  const m = Math.floor(s / 60)
  if (m < 60) return `${m}m ${s % 60}s`
  const h = Math.floor(m / 60)
  return `${h}h ${m % 60}m`
}

const UNITS = ['B', 'KB', 'MB', 'GB', 'TB']

export function bytes(n: number | null | undefined, digits = 1): string {
  if (n == null || !Number.isFinite(n)) return '—'
  let v = n
  let i = 0
  while (v >= 1024 && i < UNITS.length - 1) {
    v /= 1024
    i++
  }
  return `${v.toFixed(i === 0 ? 0 : digits)} ${UNITS[i]}`
}

export function megabytes(mb: number): string {
  return bytes(mb * 1024 * 1024)
}

export function percent(n: number, digits = 1): string {
  if (!Number.isFinite(n)) return '—'
  if (n > 0 && n < 0.1) return '<0.1%'
  return `${n.toFixed(digits)}%`
}

export function shortSha(sha: string | undefined): string {
  return sha ? sha.slice(0, 7) : ''
}

export function pluralize(n: number, one: string, many = `${one}s`): string {
  return `${n} ${n === 1 ? one : many}`
}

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

const DAY = 86_400_000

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
