import { describe, expect, it } from 'vitest'
import { hasShape, nearest, stretches } from './trendLine'

const at = (min: number) => new Date(min * 60_000).toISOString()
const minutes = (all: ReturnType<typeof stretches>) => all.map((s) => s.map((r) => r.at / 60_000))

describe('stretches', () => {
  it('keeps what lies in the window', () => {
    expect(minutes(stretches([0, 10, 20, 30].map(at), [1, 1, 1, 1], 5 * 60_000, 25 * 60_000))).toEqual([[10, 20]])
  })
  it('breaks where nothing was measured', () => {
    expect(minutes(stretches([0, 5, 10, 15, 200, 205].map(at), [1, 2, 3, 4, 5, 6], 0, 1e9))).toEqual([[0, 5, 10, 15], [200, 205]])
  })
  it('does not break at one reading that is missing', () => {
    expect(minutes(stretches([0, 5, 10, 20, 25].map(at), [1, 1, 1, 1, 1], 0, 1e9))).toEqual([[0, 5, 10, 20, 25]])
  })
  it('has nothing for no readings', () => {
    expect(stretches([], [], 0, 1e9)).toEqual([])
  })
})

it('finds the reading nearest to the pointer', () => {
  const all = stretches([0, 10, 20].map(at), [1, 2, 3], 0, 1e9).flat()
  expect(nearest(all, 14 * 60_000)?.value).toBe(2)
  expect(nearest([], 0)).toBeUndefined()
})

it('has a shape once it is wide enough to see', () => {
  const day = 1440
  const from = (minutes: number[]) => hasShape(stretches(minutes.map(at), minutes, 0, day * 60_000), 0, day * 60_000)
  expect([[], [day], [day - 10, day - 5, day], [day - 120, day - 60, day], [0, 5, 900]].map(from)).toEqual([false, false, false, true, true])
})
