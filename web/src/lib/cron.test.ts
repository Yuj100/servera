import { describe, expect, it } from 'vitest'
import { describeSchedule, isSchedule, nextRun } from './cron'

// A Tuesday.
const now = new Date('2026-12-22T15:07:30Z')
const next = (expr: string) => nextRun(expr, now)?.toISOString().slice(0, 16)

describe('describeSchedule', () => {
  it.each([
    ['* * * * *', 'every minute'],
    ['*/15 * * * *', 'every 15 minutes'],
    ['0,30 * * * *', 'every 30 minutes'],
    ['0 * * * *', 'hourly'],
    ['5 * * * *', 'hourly at :05'],
    ['0 */6 * * *', 'every 6 hours'],
    [' 5 4 * * * ', 'daily at 04:05 UTC'],
    ['0 3 * * 1', 'Mondays at 03:00 UTC'],
    ['30 8 * * mon-fri', 'weekdays at 08:30 UTC'],
    ['0 0 1 * *', 'on day 1 of the month at 00:00 UTC'],
  ])('says %s as "%s"', (expr, words) => {
    expect(describeSchedule(expr)).toBe(words)
  })
  // Steps that do not fill the hour start over at its end, so "every 7 minutes" would not be true.
  it.each(['*/7 * * * *', '5,35 * * * *', '30 */6 * * *', '0 9-17 * * *', '0 3 1 1 *', '0 3 1 * 1', '*/5 3 * * *', '0 3 * * 1,3', '* 3 * * *'])('leaves %s as it is', (expr) => {
    expect(describeSchedule(expr)).toBe(`${expr} UTC`)
  })
  it('leaves what only the server reads alone', () => {
    expect(describeSchedule('@every 90m')).toBe('@every 90m')
  })
})

describe('isSchedule', () => {
  it.each(['* * * * *', '*/15 * * * *', '0 3 * * 1-5', '0,30 9-17/2 1 jan,JUL ?', '5/10 * * * *', '@hourly', '@every 90m', 'TZ=Europe/Istanbul 0 3 * * *'])('takes %s', (expr) => {
    expect(isSchedule(expr)).toBe(true)
  })
  it.each(['', '* * * *', '* * * * * *', '60 * * * *', '* 24 * * *', '* * 0 * *', '* * * 13 *', '* * * * 7', '*/0 * * * *', '9-5 * * * *', '1-2-3 * * * *', '1/2/3 * * * *', 'daily', '* * * * mondays', ', * * * *'])(
    'does not take "%s"',
    (expr) => {
      expect(isSchedule(expr)).toBe(false)
    },
  )
})

describe('nextRun', () => {
  it('is the next minute that fits, never the one that runs now', () => {
    expect(next('* * * * *')).toBe('2026-12-22T15:08')
    expect(next('*/15 * * * *')).toBe('2026-12-22T15:15')
    expect(next('7 15 * * *')).toBe('2026-12-23T15:07')
    expect(nextRun('15 15 * * *', new Date('2026-12-22T15:15:00Z'))?.toISOString()).toBe('2026-12-23T15:15:00.000Z')
  })
  it('goes on to another day, month and year', () => {
    expect(next('0 3 * * *')).toBe('2026-12-23T03:00')
    expect(next('0 3 * * 1')).toBe('2026-12-28T03:00')
    expect(next('0 0 1 * *')).toBe('2027-01-01T00:00')
    expect(next('30 6 31 jan,mar *')).toBe('2027-01-31T06:30')
    expect(next('0 12 29 2 *')).toBe('2028-02-29T12:00')
  })
  it('takes either of a day and a weekday, but both when one of them is a step of all', () => {
    expect(next('0 0 25 * 4')).toBe('2026-12-24T00:00')
    expect(next('0 0 * * 5')).toBe('2026-12-25T00:00')
    expect(next('0 0 */2 * 5')).toBe('2026-12-23T00:00')
  })
  it('has no answer for a day that never comes, or an expression only the server reads', () => {
    expect(next('0 0 31 2 *')).toBeUndefined()
    expect(next('@hourly')).toBeUndefined()
    expect(next('nonsense')).toBeUndefined()
  })
})
