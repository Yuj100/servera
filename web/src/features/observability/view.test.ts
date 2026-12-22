import { describe, expect, it } from 'vitest'
import type { ObsMetric, SeriesResult } from '@/lib/types'
import { drawnOf } from './view'

const times = ['2026-12-22T10:00:00Z', '2026-12-22T10:01:00Z', '2026-12-22T10:02:00Z']
const answer = (metric: ObsMetric, values: Record<string, Array<number | null>>): SeriesResult => ({
  metric,
  since: times[0],
  step: '1m0s',
  times,
  series: Object.entries(values).map(([id, v]) => ({ id, name: id, values: v })),
  warnings: [],
})

describe('drawnOf', () => {
  it('reads CPU as a share of one core and keeps what is measured now', () => {
    expect(drawnOf(answer('cpu', { api: [0.5, null, 0.25] }), 'cpu', 1).series[0].values).toEqual([50, null, 25])
  })
  it('leaves the minute that still runs out of what is counted', () => {
    expect(drawnOf(answer('requests', { api: [7, 9, 1] }), 'requests', 1).series[0].values).toEqual([7, 9, null])
  })
  it('leaves out services nobody asked anything, and those that were not measured', () => {
    expect(drawnOf(answer('requests', { api: [0, 4, 0], db: [0, 0, 0] }), 'requests', 1).series.map((s) => s.id)).toEqual(['api'])
    expect(drawnOf(answer('memory', { api: [0, 0, 0], old: [null, null, null] }), 'memory', 1).series.map((s) => s.id)).toEqual(['api'])
  })
  it('reaches over the whole range, also where less was kept', () => {
    const d = drawnOf(answer('requests', {}), 'requests', 168)
    expect(d.span![1] - d.span![0]).toBe(168 * 3_600_000)
    expect(d.span![1]).toBe(Date.parse(times[2]))
    expect(drawnOf({ ...answer('requests', {}), times: null }, 'requests', 1).span).toBeUndefined()
  })
})
