import { capital, duration } from '@/lib/format'
import type { CronRun } from '@/lib/types'

/** What a program printed about its own end, when the server found it in its output. */
export const ownWords = (detail = '') => / it last printed: ([\s\S]+)$/.exec(detail)?.[1]

/** What a run of a cron job says in a list: how it went, and when it failed or did not start, why. */
export function runWords(r: CronRun): { title: string; note?: string } {
  const took = () => duration(Date.parse(r.finishedAt ?? r.startedAt) - Date.parse(r.startedAt))
  switch (r.status) {
    case 'running':
      return { title: 'Running' }
    case 'skipped':
      return { title: 'Skipped', note: 'The one before it was still running' }
    case 'stopped':
      return { title: `Stopped after ${took()}` }
    case 'failed':
      // Without an exit code it never ran to an end, and what the server knows says more than a time.
      if (r.exitCode == null) return { title: 'Failed', note: r.detail ? capital(r.detail) : undefined }
      if (r.exitCode === 137) return { title: `Failed after ${took()}`, note: 'It was killed, usually for lack of memory' }
      return { title: `Failed after ${took()}`, note: ownWords(r.detail) ?? `Exit code ${r.exitCode}` }
    default:
      return { title: `Finished in ${took()}` }
  }
}

/** What it printed; `cut` when only the end of it was kept: from a line's beginning, or from within a long one. */
export const printed = (output: string): { text: string; cut: boolean } =>
  output.startsWith('…\n') ? { text: output.slice(2), cut: true } : { text: output, cut: output.startsWith('…') }

/** How long until the next look: soon while one runs, and right after the next one is due. */
export function nextLook(data: { runs: CronRun[]; nextRunAt?: string } | undefined, now = Date.now()): number {
  if (data?.runs.some((r) => r.status === 'running')) return 2000
  const due = data?.nextRunAt ? Date.parse(data.nextRunAt) - now + 1500 : Infinity
  return Math.min(30_000, Math.max(1500, due))
}

/**
 * Whether the older runs have to be read again: a job of every minute leaves a gap between them and
 * the newest after a while, and one that ended would run on among them.
 */
export const fellApart = (newest: CronRun[], older: CronRun[]): boolean => {
  const known = new Set(newest.map((r) => r.id))
  return !older.some((r) => known.has(r.id)) || older.some((r) => r.status === 'running' && !known.has(r.id))
}
