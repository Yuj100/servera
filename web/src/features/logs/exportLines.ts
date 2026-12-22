import { stripAnsi } from '@/lib/logStreams'
import type { LogPage, LogRecord } from '@/lib/types'

export const FORMATS = [
  { id: 'text', name: 'Text', ending: 'log', type: 'text/plain' },
  { id: 'json', name: 'JSON', ending: 'jsonl', type: 'application/x-ndjson' },
  { id: 'csv', name: 'CSV', ending: 'csv', type: 'text/csv' },
] as const
export type Format = (typeof FORMATS)[number]['id']

/** The most lines one file holds. */
export const MOST = 50_000

/** A line with everything that is known about it, as JSON. */
export function asJSON(l: LogRecord, where?: { project: string; environment: string }) {
  return {
    timestamp: l.ts,
    message: l.message,
    severity: l.level,
    attributes: l.attributes ?? {},
    tags: { ...where, service: l.serviceId, serviceName: l.service, deployment: l.deploymentId, replica: l.replica, stream: l.stream },
  }
}

function csvCell(v: unknown): string {
  const s = v == null ? '' : typeof v === 'string' ? v : JSON.stringify(v)
  return /[",\r\n]/.test(s) ? `"${s.replaceAll('"', '""')}"` : s
}

/** Lines as text, as JSON (one object on each line) or as a table. */
export function written(lines: LogRecord[], format: Format): string {
  if (format === 'json') return lines.map((l) => JSON.stringify(asJSON(l))).join('\n')
  if (format === 'csv') {
    const rows = lines.map((l) => [l.ts, l.service, l.level, l.message, l.attributes, l.deploymentId, l.replica].map(csvCell).join(','))
    return ['timestamp,service,level,message,attributes,deployment,replica', ...rows].join('\n')
  }
  return lines.map((l) => `${l.ts} ${l.service} [${l.level}] ${stripAnsi(l.message)}${l.attributes ? ` ${JSON.stringify(l.attributes)}` : ''}`).join('\n')
}

/**
 * Every line of a search, oldest first: page by page from the newest, up to `most` of them. It stops
 * where it is when `onCount` says so, by returning false.
 */
export async function readAll(page: (before?: string) => Promise<LogPage>, onCount: (n: number) => boolean | void, most = MOST): Promise<LogRecord[]> {
  const pages: LogRecord[][] = []
  let before: string | undefined
  for (let n = 0; n < most; ) {
    const p = await page(before)
    if (!p.entries.length) break
    pages.unshift(p.entries)
    n += p.entries.length
    if (onCount(Math.min(n, most)) === false || !p.hasMore || !p.oldest) break
    before = p.oldest
  }
  return pages.flat().slice(-most)
}

/** Hands a text to the browser as a file. */
export function saveFile(name: string, text: string, type: string) {
  const url = URL.createObjectURL(new Blob([text], { type }))
  const a = document.createElement('a')
  a.href = url
  a.download = name
  a.click()
  setTimeout(() => URL.revokeObjectURL(url), 1000)
}
