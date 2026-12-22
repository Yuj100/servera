import { duration } from '@/lib/format'
import type { FunctionCall } from '@/lib/types'

/** One thing a function was asked, as it went the last time. */
export interface Asked extends FunctionCall {
  key: string
  /** Its path without the query. */
  place: string
  /** It broke, or gave no answer: trouble of the function's own. An answer of 400 to 499 is the caller's. */
  failed: boolean
  note?: string
}

/** What a function was asked lately: each place once per outcome, newest first. */
export function asked(recent: FunctionCall[]): Asked[] {
  const seen = new Map<string, Asked>()
  for (const r of recent) {
    const place = r.path.replace(/\?.*$/, '')
    const key = `${r.method} ${place} ${r.status && r.status < 400 ? 'ok' : r.status}`
    const failed = r.status === 0 || r.status >= 500
    if (!seen.has(key)) seen.set(key, { ...r, key, place, failed, note: failed ? (r.status ? `Answered ${r.status}` : `No answer after ${duration(r.durationMs)}`) : undefined })
  }
  return [...seen.values()]
}

/** In the order they first came, so that a row stays where it is while the next answers come in. */
export function inPlace(now: Asked[], order: string[]): { rows: Asked[]; order: string[] } {
  const known = new Set(order)
  const next = [...now.map((a) => a.key).filter((k) => !known.has(k)), ...order]
  const at = new Map(next.map((k, i) => [k, i]))
  return { rows: [...now].sort((a, b) => at.get(a.key)! - at.get(b.key)!), order: next.length === order.length ? order : next }
}
