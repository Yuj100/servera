// An image update's window (ADR 0053): when a newer image of the tag is applied by itself, in UTC.
import type { UpdateWindow } from './types'

// The week as the calendar reads it here, Monday first; the values are the server's (0 is Sunday).
export const DAYS: Array<[number, string, string]> = [
  [1, 'M', 'Monday'],
  [2, 'T', 'Tuesday'],
  [3, 'W', 'Wednesday'],
  [4, 'T', 'Thursday'],
  [5, 'F', 'Friday'],
  [6, 'S', 'Saturday'],
  [0, 'S', 'Sunday'],
]
export const HOURS = Array.from({ length: 24 }, (_, h) => h)
export const hh = (h: number) => `${String(h).padStart(2, '0')}:00`

/** The first default window: early morning, every day, when most services are quiet. */
export const DEFAULT_WINDOW: UpdateWindow = { startHour: 2, endHour: 5 }

/** "02:00–05:00 UTC is 05:00–08:00 here": the window in the browser's own time, when it differs. */
export function localHint(w: UpdateWindow): string | null {
  const offset = -new Date().getTimezoneOffset() / 60
  if (offset === 0) return null
  const at = (h: number) => {
    const local = (((h + offset) % 24) + 24) % 24
    return Number.isInteger(local) ? hh(local) : `${String(Math.floor(local)).padStart(2, '0')}:${String(Math.round((local % 1) * 60)).padStart(2, '0')}`
  }
  return `${at(w.startHour)}–${at(w.endHour)} your time`
}

/** The days of the week in as few words as they take: "Weekdays", "Mon–Sat", "Mon, Wed, Fri". */
function describeDays(days: number[] = []): string {
  const at = DAYS.flatMap(([d], i) => (days.includes(d) ? i : []))
  if (at.length === 0 || at.length === 7) return 'Every day'
  if (at.join('') === '01234') return 'Weekdays'
  if (at.join('') === '56') return 'Weekends'
  const name = (i: number) => DAYS[i][2].slice(0, 3)
  const last = at[at.length - 1]
  if (at.length > 2 && last - at[0] === at.length - 1) return `${name(at[0])}–${name(last)}`
  return at.map(name).join(', ')
}

/** "Every day, 02:00–05:00 UTC", "Mon, Sat, 22:00–04:00 UTC"; without the hours when it is open all day. */
export function describeWindow(w: UpdateWindow): string {
  const when = describeDays(w.days)
  return w.startHour === w.endHour ? when : `${when}, ${hh(w.startHour)}–${hh(w.endHour)} UTC`
}

/** When the window opens next, for a pending update: "Wednesday 02:00 UTC". */
export function nextWindow(w: UpdateWindow, now = new Date()): string {
  for (let i = 0; i < 8 * 24; i++) {
    const t = new Date(now.getTime() + i * 3_600_000)
    const day = (w.startHour > w.endHour && t.getUTCHours() < w.endHour ? (t.getUTCDay() + 6) % 7 : t.getUTCDay())
    const h = t.getUTCHours()
    const inHours =
      w.startHour === w.endHour ? true : w.startHour < w.endHour ? h >= w.startHour && h < w.endHour : h >= w.startHour || h < w.endHour
    if (inHours && (!w.days?.length || w.days.includes(day))) {
      return i === 0 ? 'now' : `${DAYS.find((d) => d[0] === t.getUTCDay())?.[2]} ${hh(h)} UTC`
    }
  }
  return 'never'
}
