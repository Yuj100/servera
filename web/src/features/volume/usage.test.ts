import { describe, expect, it } from 'vitest'
import { nearest, roundSize, tight, usageOf } from './usage'

const at = (m: number) => new Date(Date.UTC(2026, 11, 22, 10, m)).toISOString()
const GB = 1024 ** 3

describe('the usage of a volume', () => {
  it('is what was measured, in runs that end where a measurement is missing', () => {
    const u = usageOf([at(0), at(1), at(2), at(3), at(4)], [null, 10, 12, null, 20])
    expect(u.points.map((p) => p.v)).toEqual([10, 12, 20])
    expect(u.runs.map((r) => r.map((p) => p.v))).toEqual([[10, 12], [20]])
    expect(u.growth).toBe(10)
  })
  it('does not grow by one measurement', () => {
    expect(usageOf([at(0), at(1)], [null, 7]).growth).toBeUndefined()
    expect(usageOf([], []).points).toEqual([])
  })
  it('stands under a round size', () => {
    expect(roundSize(3.4 * GB)).toBe(4 * GB)
    expect(roundSize(4 * GB)).toBe(5 * GB)
    expect(roundSize(1000 * GB)).toBe(1024 * GB)
    expect(roundSize(700)).toBe(800)
    expect(roundSize(0)).toBe(1)
  })
  it('says when its disk is almost full, as the alert does', () => {
    expect(tight(40 * GB, 160 * GB)).toBeUndefined()
    expect(tight(15 * GB, 160 * GB)).toBe('warning')
    expect(tight(4 * GB, 20 * GB)).toBe('warning')
    expect(tight(0.9 * GB, 20 * GB)).toBe('danger')
  })
  it('is read at the nearest measurement', () => {
    const { points } = usageOf([at(0), at(10), at(20)], [1, 2, 3])
    expect(nearest(points, Date.parse(at(6)))).toBe(1)
    expect(nearest(points, Date.parse(at(40)))).toBe(2)
  })
})
