import type { HTTPMetrics } from '@/lib/types'

/**
 * Requests a minute, by the steps they were counted in. The newest step is still being counted, so it
 * says less than there is and is left out.
 */
export function requestRate(points: Pick<HTTPMetrics['summary'], 'ts' | 'requests'>[]): Array<{ ts: string; value: number }> {
  if (points.length < 2) return []
  const minutes = (Date.parse(points[1].ts) - Date.parse(points[0].ts)) / 60_000
  return points.slice(0, -1).map((p) => ({ ts: p.ts, value: p.requests / minutes }))
}
