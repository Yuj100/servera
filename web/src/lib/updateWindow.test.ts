import { describe, expect, it } from 'vitest'
import { describeWindow, nextWindow } from './updateWindow'

describe('nextWindow', () => {
  // 2026-12-16 is a Wednesday.
  const wed = (h: number) => new Date(Date.UTC(2026, 11, 16, h, 30))
  it('is now inside the window', () => {
    expect(nextWindow({ startHour: 2, endHour: 5 }, wed(3))).toBe('now')
  })
  it('names the next opening', () => {
    expect(nextWindow({ startHour: 2, endHour: 5 }, wed(12))).toBe('Thursday 02:00 UTC')
    expect(nextWindow({ startHour: 2, endHour: 5, days: [6] }, wed(12))).toBe('Saturday 02:00 UTC')
  })
  it('counts a window past midnight from the day it began', () => {
    // Saturday nights: open on Sunday 01:30, as Saturday's window runs until 04:00.
    expect(nextWindow({ startHour: 22, endHour: 4, days: [6] }, new Date(Date.UTC(2026, 11, 20, 1, 30)))).toBe('now')
    expect(nextWindow({ startHour: 22, endHour: 4, days: [6] }, wed(12))).toBe('Saturday 22:00 UTC')
  })
})

describe('describeWindow', () => {
  it('names the days in the order of a week, and the hours', () => {
    expect(describeWindow({ startHour: 2, endHour: 5 })).toBe('Every day, 02:00–05:00 UTC')
    expect(describeWindow({ startHour: 22, endHour: 4, days: [0, 6, 1] })).toBe('Mon, Sat, Sun, 22:00–04:00 UTC')
    expect(describeWindow({ startHour: 3, endHour: 3, days: [] })).toBe('Every day')
    expect(describeWindow({ startHour: 2, endHour: 5, days: [1, 2, 3, 4, 5] })).toBe('Weekdays, 02:00–05:00 UTC')
    expect(describeWindow({ startHour: 3, endHour: 3, days: [0, 6] })).toBe('Weekends')
    expect(describeWindow({ startHour: 3, endHour: 3, days: [1, 2, 3, 4, 5, 6] })).toBe('Mon–Sat')
    expect(describeWindow({ startHour: 0, endHour: 0, days: [1, 2, 3, 4, 5] })).toBe('Weekdays')
    expect(describeWindow({ startHour: 2, endHour: 5, days: [0, 6] })).toBe('Weekends, 02:00–05:00 UTC')
  })
})
