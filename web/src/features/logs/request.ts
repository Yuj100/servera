import { bytes, latency } from '@/lib/format'
import type { HTTPLogEntry } from '@/lib/types'
import type { Column, Line } from './line'
import { tokens } from './query'

/** The edge keeps this many requests of a service in memory, and nothing older. */
export const KEPT = 5000

export interface Request extends HTTPLogEntry {
  /** Short, and the same whenever it is read again: an address names it. */
  key: string
}

/** A text as a few letters (cyrb53): of the thousands that are kept no two are the same. */
function short(text: string): string {
  let [a, b] = [0xdeadbeef, 0x41c6ce57]
  for (let i = 0; i < text.length; i++) {
    const c = text.charCodeAt(i)
    a = Math.imul(a ^ c, 2654435761)
    b = Math.imul(b ^ c, 1597334677)
  }
  a = Math.imul(a ^ (a >>> 16), 2246822507) ^ Math.imul(b ^ (b >>> 13), 3266489909)
  b = Math.imul(b ^ (b >>> 16), 2246822507) ^ Math.imul(a ^ (a >>> 13), 3266489909)
  return (4294967296 * (2097151 & b) + (a >>> 0)).toString(36)
}

/**
 * New requests put before the ones that are there, newest first. The edge gives a request no number of
 * its own, so one is told from another by all that is known about it.
 */
export function merged(have: Request[], fresh: HTTPLogEntry[]): Request[] {
  const known = new Set(have.map((r) => r.key))
  const added: Request[] = []
  const times = new Map<string, number>()
  for (const e of fresh) {
    const id = [e.ts, e.node, e.method, e.host, e.path, e.status, e.durationMs, e.clientIp].join(' ')
    const n = times.get(id) ?? 0
    times.set(id, n + 1)
    const key = short(n ? `${id} ${n}` : id)
    if (!known.has(key)) added.push({ ...e, key })
  }
  if (!added.length) return have
  const all = [...added, ...have]
  if (have.length && Date.parse(added[added.length - 1].ts) < Date.parse(have[0].ts)) all.sort((a, b) => Date.parse(b.ts) - Date.parse(a.ts))
  return all.slice(0, KEPT)
}

/**
 * Whether a request fits a search: every word of it stands in the method, address, status, person or
 * program. 5xx is a class of statuses, and a word after - must not be there.
 */
export function matcher(q: string): (r: HTTPLogEntry) => boolean {
  const tests = tokens(q).map((t) => {
    const not = t.length > 1 && t.startsWith('-')
    const word = (not ? t.slice(1) : t).replaceAll('"', '').toLowerCase()
    const cls = /^([1-5])xx$/.exec(word)?.[1]
    const status = /^[1-5]\d\d$/.test(word) ? Number(word) : undefined
    const fits = (r: HTTPLogEntry) =>
      cls
        ? Math.floor(r.status / 100) === Number(cls)
        : r.status === status || [r.method, r.host + r.path, r.path, r.clientIp, r.userAgent, r.requestId, r.node].some((v) => v?.toLowerCase().includes(word))
    return (r: HTTPLogEntry) => fits(r) !== not
  })
  return (r) => tests.every((t) => t(r))
}

export const COLUMNS: Column[] = [
  { id: 'method', width: '7ch' },
  { id: 'status', width: '3ch' },
  { id: 'took', width: '6ch', end: true },
]

const known = new WeakMap<Request, Line>()

export function requestLine(r: Request): Line {
  let line = known.get(r)
  if (!line) {
    line = { key: r.key, ts: r.ts, text: r.path, cells: { method: r.method, status: String(r.status), took: latency(r.durationMs) }, error: r.status >= 500 }
    known.set(r, line)
  }
  return line
}

/** All that is known about a request, by name; the word that finds others like it where there is one. */
export function facts(r: HTTPLogEntry): Array<{ name: string; value: string; like?: string }> {
  const quoted = (v: string) => (/\s/.test(v) ? `"${v}"` : v)
  return [
    { name: 'Status', value: String(r.status), like: String(r.status) },
    { name: 'Duration', value: latency(r.durationMs) },
    { name: 'Size', value: bytes(r.bytes) },
    { name: 'Domain', value: r.host, like: r.host },
    { name: 'IP', value: r.clientIp, like: r.clientIp },
    ...(r.userAgent ? [{ name: 'User agent', value: r.userAgent, like: quoted(r.userAgent) }] : []),
    { name: 'Protocol', value: r.proto },
    ...(r.requestId ? [{ name: 'Request ID', value: r.requestId, like: r.requestId }] : []),
    ...(r.node ? [{ name: 'Server', value: r.node, like: quoted(r.node) }] : []),
  ]
}
