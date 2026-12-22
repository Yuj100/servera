import { describe, expect, it } from 'vitest'
import { bytes } from '@/lib/format'
import type { MetricPoint } from '@/lib/types'
import { clockMarks, drawn, moments, nearest, pieces, scaleTop, usualStep } from './day'

const MINUTE = 60_000
const start = new Date(2026, 11, 22, 3, 10).getTime()
const point = (i: number, over: Partial<MetricPoint> = {}): MetricPoint => ({ ts: new Date(start + i * MINUTE).toISOString(), cpuPercent: 10, memoryBytes: 2, memoryTotal: 8, diskFree: 25, diskTotal: 100, ...over })

describe('a measure over time', () => {
  it('is a share of the most there can be', () => {
    const list = [point(0)]
    expect(moments(list, 'cpu')[0].value).toBeCloseTo(0.1)
    expect(moments(list, 'memory')[0].value).toBe(0.25)
    expect(moments(list, 'disk')[0].value).toBe(0.75)
  })
  it('leaves out what was not measured', () => {
    expect(moments([point(0, { diskTotal: undefined }), point(1, { diskFree: undefined }), point(2)], 'disk')).toHaveLength(1)
    expect(moments([point(0, { memoryTotal: 0 })], 'memory')).toEqual([])
  })
  it('is broken where nothing was measured', () => {
    const list = moments([0, 1, 2, 9, 10].map((i) => point(i)), 'cpu')
    expect(usualStep(list)).toBe(MINUTE)
    expect(pieces(list, usualStep(list)).map((p) => p.length)).toEqual([3, 2])
    expect(pieces([], 0)).toEqual([])
  })
  it('reaches both edges when it was measured all along, and only then', () => {
    const at = (...minutes: number[]) => minutes.map((m) => ({ at: m, value: 0.5 }))
    expect(drawn(at(6, 11, 16, 21), 5, 5, 23)).toEqual([6, 21])
    expect(drawn(at(40, 45, 50), 5, 5, 90)).toEqual([5, 90])
    expect(drawn([], 0, 5, 23)).toEqual([5, 23])
    expect(drawn(at(6), 0, 5, 23)).toEqual([5, 23])
  })
  it('is read at its closest moment', () => {
    const list = [0, 1, 5].map((at) => ({ at, value: 0 }))
    expect([-3, 0.4, 0.6, 2.9, 3.1, 99].map((t) => nearest(list, t)?.at)).toEqual([0, 0, 1, 1, 5, 5])
    expect(nearest([], 1)).toBeUndefined()
  })
  it('takes a round scale that leaves its peak some room', () => {
    const top = (value: number) => scaleTop([{ at: 0, value }])
    expect([0.01, 0.07, 0.15, 0.3, 0.5, 0.97].map(top)).toEqual([0.05, 0.1, 0.2, 0.5, 1, 1])
    expect(scaleTop([])).toBe(0.05)
  })
  it('has a round top in the unit it is written in', () => {
    const GB = 1024 ** 3
    const top = (of: number, value: number) => bytes(scaleTop([{ at: 0, value }], of) * of)
    expect(top(911 * GB, 0.17)).toBe('200 GB')
    expect(top(16 * GB, 0.2)).toBe('5 GB')
    expect(top(4 * GB, 0.08)).toBe('500 MB')
    expect(top(4 * GB, 0.1)).toBe('1 GB')
    expect(top(7.7 * GB, 0.56)).toBe('7.7 GB')
    expect(top(1.8 * 1024 * GB, 0.45)).toBe('1.8 TB')
  })
})

describe('the clock under it', () => {
  const labels = (hours: number) => clockMarks(start, start + hours * 60 * MINUTE).map((m) => m.label)
  it('stands at round times', () => {
    expect(labels(1)).toEqual(['03:15', '03:30', '03:45', '04:00'])
    expect(labels(24)).toEqual(['06:00', '12:00', '18:00', '00:00'])
    expect(labels(168)).toEqual(['23 Dec', '24 Dec', '25 Dec', '26 Dec', '27 Dec', '28 Dec', '29 Dec'])
  })
})
