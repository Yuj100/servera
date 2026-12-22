import { describe, expect, it } from 'vitest'
import { axisOf, finished, nearest, perStep, runs, slotsOf, stepAt, stepMs, stepName, type Unit } from './chart'

const MB = 1024 * 1024
const labels = (max: number, unit: Unit) => axisOf(max, unit).ticks.map((t) => t.label)

describe('axisOf', () => {
  it('steps by round numbers and says its unit once, at the top', () => {
    expect(labels(76 * MB, 'bytes')).toEqual(['0', '20', '40', '60', '80 MB'])
    expect(labels(260, 'ms')).toEqual(['0', '100', '200', '300 ms'])
    expect(labels(42, 'percent')).toEqual(['0', '10', '20', '30', '40', '50%'])
    expect(labels(231, 'count')).toEqual(['0', '50', '100', '150', '200', '250'])
  })

  it('gives every label the decimals of its step', () => {
    expect(labels(9.1, 'percent')).toEqual(['0', '2', '4', '6', '8', '10%'])
    expect(labels(12.4, 'percent')).toEqual(['0', '5', '10', '15%'])
    expect(labels(118, 'percent')).toEqual(['0', '25', '50', '75', '100', '125%'])
    expect(labels(1.02 * 1024 * MB, 'bytes')).toEqual(['0', '0.5', '1.0', '1.5 GB'])
  })

  it('goes on in the next unit instead of in thousands of the last', () => {
    expect(labels(980, 'ms')).toEqual(['0', '0.2', '0.4', '0.6', '0.8', '1.0 s'])
    expect(labels(4200, 'ms')).toEqual(['0', '1', '2', '3', '4', '5 s'])
    expect(labels(790 * MB, 'bytes')).toEqual(['0', '200', '400', '600', '800 MB'])
    expect(labels(900 * MB, 'bytes')).toEqual(['0', '0.2', '0.4', '0.6', '0.8', '1.0 GB'])
    expect(labels(1010 * MB, 'bytes')).toEqual(['0', '0.2', '0.4', '0.6', '0.8', '1.0 GB'])
    expect(labels(4_100, 'count')).toEqual(['0', '1,000', '2,000', '3,000', '4,000', '5,000'])
    expect(labels(9_400, 'count')).toEqual(['0', '2k', '4k', '6k', '8k', '10k'])
  })

  it('keeps its labels within the narrow strip beside the grid', () => {
    for (const [unit, most] of [['count', 1e11], ['percent', 700], ['bytes', 1e17], ['ms', 700_000]] as const) {
      for (let max = 1; max < most; max *= 1.07) {
        for (const { label } of axisOf(max, unit).ticks) expect(label.length, label).toBeLessThanOrEqual(6)
      }
    }
  })

  it('counts in whole numbers', () => {
    expect(labels(0, 'count')).toEqual(['0', '1', '2', '3', '4'])
    expect(labels(7, 'count')).toEqual(['0', '2', '4', '6', '8'])
    expect(labels(11, 'count')).toEqual(['0', '5', '10', '15'])
  })

  it('does not make a mountain of next to nothing', () => {
    expect(axisOf(0.3, 'percent').top).toBe(5)
    expect(axisOf(2, 'ms').top).toBe(10)
    expect(axisOf(0, 'bytes').top).toBe(1024)
  })

  it('always reaches the highest value, and never far above it', () => {
    for (const unit of ['count', 'percent', 'bytes', 'ms'] as const) {
      for (let max = unit === 'bytes' ? 1100 : 13; max < 1e12; max *= 1.37) {
        const { top, ticks } = axisOf(max, unit)
        expect(top).toBeGreaterThanOrEqual(max * (1 - 1e-9))
        expect(max / top).toBeGreaterThan(0.6)
        expect(ticks.length).toBeGreaterThanOrEqual(3)
        expect(ticks.length).toBeLessThanOrEqual(6)
      }
    }
  })
})

describe('runs', () => {
  it('breaks a line where nothing was measured', () => {
    expect(runs([null, 1, 2, null, null, 3, null])).toEqual([[1, 2], [5, 5]])
    expect(runs([0, 0])).toEqual([[0, 1]])
    expect(runs([null])).toEqual([])
  })
})

describe('nearest and stepAt', () => {
  const times = [0, 10, 20, 30]
  it('finds the measured step a pointer is nearest to', () => {
    expect(nearest(times, 14, () => true)).toBe(1)
    expect(nearest(times, 16, () => true)).toBe(2)
    expect(nearest(times, 14, (i) => i === 3)).toBe(3)
    expect(nearest(times, 14, () => false)).toBeNull()
  })
  it('finds the step a moment of another chart falls into', () => {
    expect(stepAt(times, 19, 10)).toBe(1)
    expect(stepAt(times, 39, 10)).toBe(3)
    expect(stepAt(times, 40, 10)).toBeNull()
    expect(stepAt(times, -1, 10)).toBeNull()
  })
})

describe('stepMs', () => {
  it('reads how the server writes a duration', () => {
    expect(stepMs('1m0s')).toBe(60_000)
    expect(stepMs('15m0s')).toBe(900_000)
    expect(stepMs('1h0m0s')).toBe(3_600_000)
    expect(stepMs('300s')).toBe(300_000)
  })
})

it('a count says over how long it is counted', () => {
  expect(['1m0s', '5m0s', '15m0s', '1h0m0s'].map((s) => perStep(stepMs(s)))).toEqual(['per minute', 'per 5 min', 'per 15 min', 'per hour'])
})

describe('finished', () => {
  it('leaves out the step that is still being counted', () => {
    expect(finished([4, 5, 1])).toEqual([4, 5, null])
    expect(finished([])).toEqual([])
  })
})

describe('stepName', () => {
  const now = new Date(2026, 11, 22, 15, 0).getTime()
  const at = (...t: [number, number, number]) => new Date(2026, 11, ...t).getTime()
  it('says the clock, the span of a longer step, and the day when it is not today', () => {
    expect(stepName(at(22, 14, 5), 60_000, now)).toBe('14:05')
    expect(stepName(at(22, 14, 5), 300_000, now)).toBe('14:05 – 14:10')
    expect(stepName(at(20, 23, 0), 3_600_000, now)).toBe('20 Dec, 23:00 – 00:00')
  })
})

describe('slotsOf', () => {
  const ids = Array.from({ length: 12 }, (_, i) => `s${i}`)
  it('gives the first services a colour each, whatever is chosen', () => {
    expect([...slotsOf(ids, [])]).toEqual(ids.slice(0, 8).map((id, i) => [id, i]))
    expect(slotsOf(ids, ['s3']).get('s3')).toBe(3)
  })
  it('gives a chosen one of the others the place of the last that is not chosen', () => {
    const slots = slotsOf(ids, ['s9', 's7', 's11'])
    expect([...slots.keys()]).toEqual(['s0', 's1', 's2', 's3', 's4', 's11', 's9', 's7'])
    expect([slots.get('s7'), slots.get('s9'), slots.has('s6'), slots.has('s10')]).toEqual([7, 6, false, false])
  })
  it('has eight places and no more, whatever is chosen', () => {
    expect([...slotsOf(ids, ids).keys()]).toEqual(ids.slice(0, 8))
    expect(slotsOf(ids, ['gone'])).toEqual(slotsOf(ids, []))
  })
})
