import { count, pluralize } from '@/lib/format'
import type { LogRecord, SeriesResult, UUID } from '@/lib/types'
import { lineOf } from '../logs/line'

/** What went wrong in a service in the span Health shows. */
export interface Failure {
  serviceId: UUID
  service: string
  /** How many of its requests failed: "38 of 1,240 requests failed". */
  requests?: string
  /** What the newest error it wrote says. */
  words?: string
  /** How many errors it wrote, when it was more than one. */
  errors?: string
  /** The last time something went wrong. */
  at: string
}

/** What each service failed to answer, from its requests and the share of them that failed, step by step. */
export function failedRequests(requests: SeriesResult, errors: SeriesResult): Failure[] {
  return errors.series.flatMap((s) => {
    const asked = requests.series.find((r) => r.id === s.id)
    // The two were asked for one after the other, so a step can be missing in one of them.
    const by = new Map((requests.times ?? []).map((t, i) => [t, asked?.values[i] ?? 0]))
    let failed = 0
    let last: string | undefined
    ;(errors.times ?? []).forEach((t, i) => {
      const share = s.values[i]
      if (!share) return
      failed += Math.max(1, Math.round(((by.get(t) ?? 0) * share) / 100))
      last = t
    })
    if (!last) return []
    const all = Math.max(failed, [...by.values()].reduce((a, b) => a + b, 0))
    const words = failed === all ? (all === 1 ? 'The only request failed' : `All ${count(all)} requests failed`) : `${count(failed)} of ${count(all)} requests failed`
    return [{ serviceId: s.id, service: s.name, requests: words, at: last }]
  })
}

/** The errors services wrote, each told by its newest one. `total` knows better than the lines when there are more. */
export function failedLines(lines: LogRecord[], total: Map<UUID, number> = new Map()): Failure[] {
  const by = new Map<UUID, LogRecord[]>()
  const kept = new Map<UUID, number>()
  for (const l of lines) {
    if (keptSecret(l.message)) kept.set(l.serviceId, (kept.get(l.serviceId) ?? 0) + 1)
    else by.set(l.serviceId, [...(by.get(l.serviceId) ?? []), l])
  }
  return [...by].map(([serviceId, own]) => {
    const newest = own.reduce((a, b) => (b.ts > a.ts ? b : a))
    const n = Math.max(own.length, (total.get(serviceId) ?? 0) - (kept.get(serviceId) ?? 0))
    return { serviceId, service: newest.service, words: wordsOf(newest), errors: n > 1 ? pluralize(n, 'error') : undefined, at: newest.ts }
  })
}

/** A web server that has no /.env to give, whoever asks for it (the check of a new version does): that is well. */
const keptSecret = (message: string) => /"(GET|HEAD) \/\.(env|git\/config)[ ?"]/.test(message)

/** What an error says, on one line and without the cross some programs draw before it. */
function wordsOf(r: LogRecord): string {
  const { text, fields } = lineOf(r)
  const [first] = text.split('\n').flatMap((l) => l.replace(/^[^\p{L}\p{N}\p{P}]+/u, '').trim() || [])
  return first ?? ((fields ?? []).map(([name, value]) => `${name}=${value}`).join('  ') || 'An error without words')
}

/** Each service once, with all that went wrong in it, the newest first. */
export function together(...all: Failure[][]): Failure[] {
  const by = new Map<UUID, Failure>()
  for (const f of all.flat()) {
    const had = by.get(f.serviceId)
    by.set(f.serviceId, had ? { ...had, ...f, at: Date.parse(had.at) > Date.parse(f.at) ? had.at : f.at } : f)
  }
  return [...by.values()].sort((a, b) => Date.parse(b.at) - Date.parse(a.at))
}

/** The servers that did not answer, from the server's "name: why". */
export function silentOnes(warnings: string[]): string[] {
  return [...new Set(warnings.map((w) => w.split(':')[0].trim()).filter(Boolean))].sort()
}
