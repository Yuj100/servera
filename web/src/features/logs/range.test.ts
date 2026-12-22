import { describe, expect, it } from 'vitest'
import { atMinute, axisTimes, backMs, covers, isBack, offered, readClock, readSpan, roundName, roundTimes, spanName, stepOf } from './range'

const at = (d: number, h: number, m = 0, s = 0) => new Date(2026, 11, d, h, m, s)
const iso = (d: number, h: number, m = 0, s = 0) => at(d, h, m, s).toISOString()
const now = at(22, 15).getTime()

describe('a span', () => {
  it('back from now has its words', () => {
    expect(['1h', '6h', '24h', '168h'].map((from) => spanName({ from }))).toEqual(['Last hour', 'Last 6 hours', 'Last 24 hours', 'Last 7 days'])
    expect(['15m', '1m', '3h', '720h'].map((from) => spanName({ from }))).toEqual(['Last 15 minutes', 'Last minute', 'Last 3 hours', 'Last 30 days'])
    expect(backMs('90m')).toBe(5_400_000)
    expect(isBack(iso(22, 1))).toBe(false)
  })

  it('between two times says only what is needed', () => {
    expect(spanName({ from: iso(22, 14, 2), until: iso(22, 14, 31) }, now)).toBe('14:02 – 14:31')
    expect(spanName({ from: iso(22, 14, 2, 5), until: iso(22, 14, 3) }, now)).toBe('14:02:05 – 14:03:00')
    expect(spanName({ from: iso(20, 14, 2), until: iso(20, 14, 31) }, now)).toBe('20 Dec, 14:02 – 14:31')
    expect(spanName({ from: iso(20, 23, 50), until: iso(21, 0, 10) }, now)).toBe('20 Dec, 23:50 – 21 Dec, 00:10')
    expect(spanName({ from: iso(20, 9, 30), until: iso(22, 0) }, now)).toBe('20 Dec, 09:30 – 21 Dec, 24:00')
    expect(spanName({ from: iso(21, 22), until: iso(22, 0) }, now)).toBe('21 Dec, 22:00 – 24:00')
    expect(spanName({ from: iso(20, 0), until: iso(21, 0) }, now)).toBe('20 Dec')
    expect(spanName({ from: iso(18, 0), until: iso(21, 0) }, now)).toBe('18 Dec – 20 Dec')
    expect(spanName({ from: iso(22, 9) }, now)).toBe('Since 09:00')
    expect(spanName({ from: iso(20, 9) }, now)).toBe('Since 20 Dec, 09:00')
  })
})

it('the menu lists the span that is shown, once', () => {
  const names = (from: string) => offered({ from }).map((o) => o.name)
  expect(names('24h')).toEqual(['Last hour', 'Last 6 hours', 'Last 24 hours', 'Last 7 days'])
  expect(names('60m')).toEqual(names('24h'))
  expect(offered({ from: '60m' })[0].from).toBe('60m')
  expect(names('720h').at(-1)).toBe('Last 30 days')
  expect(names('3h')[1]).toBe('Last 3 hours')
  expect(names(iso(22, 1))).toEqual(names('24h'))
})

it('an address says a span, or nothing', () => {
  expect(readSpan('6h', undefined)).toEqual({ from: '6h' })
  expect(readSpan('2d', undefined)).toEqual({ from: '48h' })
  expect(readSpan(iso(22, 9), iso(22, 10))).toEqual({ from: iso(22, 9), until: iso(22, 10) })
  expect(readSpan(iso(22, 9), iso(22, 8))).toEqual({ from: iso(22, 9), until: undefined })
  expect(['', 'soon', undefined].map((v) => readSpan(v, undefined))).toEqual([undefined, undefined, undefined])
})

it('a span covers what lies in it', () => {
  expect(covers({ from: '1h' }, at(22, 14, 30).getTime(), now)).toBe(true)
  expect(covers({ from: '1h' }, at(22, 13, 59).getTime(), now)).toBe(false)
  expect(covers({ from: iso(22, 9), until: iso(22, 10) }, at(22, 10).getTime(), now)).toBe(false)
  expect(covers({ from: iso(22, 9) }, at(22, 10).getTime(), now)).toBe(true)
})

describe('a typed time', () => {
  it('is read the ways people write it', () => {
    expect(['9:05', '09:05', '0905', '9.05', '9', '24:00', ' 14:30 '].map(readClock)).toEqual([545, 545, 545, 545, 540, 1440, 870])
    expect(['', '25:00', '9:75', '24:01', 'noon', '9:5'].map(readClock)).toEqual(Array(6).fill(undefined))
  })
  it('falls on its day', () => {
    expect(atMinute(at(21, 18), 545)).toEqual(at(21, 9, 5))
    expect(atMinute(at(21, 18), 1440)).toEqual(at(22, 0))
  })
})

describe('round times', () => {
  const names = (from: Date, until: Date, most: number) => {
    const r = roundTimes(from.getTime(), until.getTime(), most)
    return r.at.map((t) => roundName(t, r.step))
  }
  it('stand on the minute, the quarter, the hour', () => {
    expect(names(at(22, 14, 3), at(22, 15, 3), 6)).toEqual(['14:10', '14:20', '14:30', '14:40', '14:50', '15:00'])
    expect(names(at(22, 9, 10), at(22, 15, 10), 4)).toEqual(['10:00', '12:00', '14:00'])
    expect(names(at(22, 14, 2, 5), at(22, 14, 2, 50), 4)).toEqual(['14:02:15', '14:02:30', '14:02:45'])
  })
  it('name the day where one begins', () => {
    expect(names(at(21, 15), at(22, 15), 5)).toEqual(['18:00', '22 Dec', '06:00', '12:00'])
    expect(names(at(15, 15), at(22, 15), 8)).toEqual(['16 Dec', '17 Dec', '18 Dec', '19 Dec', '20 Dec', '21 Dec', '22 Dec'])
    expect(names(at(15, 15), at(22, 15), 3)).toEqual(['17 Dec', '19 Dec', '21 Dec'])
    expect(names(at(8, 15), at(22, 15), 3)).toEqual(['12 Dec', '16 Dec', '20 Dec'])
  })
  it('leave out the noons between many days', () => {
    expect(names(at(15, 15), at(22, 15), 16)).toEqual(['16 Dec', '17 Dec', '18 Dec', '19 Dec', '20 Dec', '21 Dec', '22 Dec'])
    expect(names(at(20, 15), at(22, 15), 5)).toEqual(['21 Dec', '12:00', '22 Dec', '12:00'])
  })
  it('stand under their moment and inside the axis', () => {
    const on = (from: Date, until: Date, width: number, room?: number) => axisTimes(from.getTime(), until.getTime(), width, room).map((a) => `${a.name} ${Math.round(a.x)}`)
    expect(on(at(22, 7, 5), at(22, 8, 5), 360)).toEqual(['07:15 60', '07:30 150', '07:45 240', '08:00 330'])
    expect(axisTimes(at(21, 8, 5).getTime(), at(22, 8, 5).getTime(), 2100).map((a) => a.name)).toEqual(['09:00', '12:00', '15:00', '18:00', '21:00', '22 Dec', '03:00', '06:00'])
    // One at an end moves inside; before a chart there is room for the first.
    expect(on(at(22, 7), at(22, 8), 360)).toEqual(['07:00 17', '07:30 180', '08:00 344'])
    expect(on(at(22, 7), at(22, 8), 360, 52)[0]).toBe('07:00 0')
    // One that would then touch the next makes way for it.
    expect(on(at(22, 14, 2), at(22, 14, 2, 59), 336)).toEqual(['14:02:15 85', '14:02:30 171', '14:02:45 256'])
    expect(on(at(22, 7), at(22, 7), 360)).toEqual([])
    expect(on(at(22, 7), at(22, 8), 0)).toEqual([])
  })
})

describe('the keys of a calendar', () => {
  it('go a day, a week or a month, and to the ends of a week that begins on Monday', () => {
    expect(stepOf('ArrowDown', 3)).toEqual({ days: 7 })
    expect(stepOf('Home', 6)).toEqual({ days: -6 })
    expect(stepOf('End', 6)).toEqual({ days: 0 })
    expect(stepOf('PageUp', 0)).toEqual({ months: -1 })
    expect(stepOf('Enter', 0)).toBeUndefined()
  })
})
