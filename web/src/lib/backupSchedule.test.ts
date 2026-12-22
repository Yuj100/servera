import { describe, expect, it } from 'vitest'
import { nextRun, presetOf, scheduleWords } from './backupSchedule'

const at = (iso: string) => Date.parse(iso)
const next = (cron: string, from: string) => {
  const t = nextRun(cron, at(from))
  return t === null ? null : new Date(t).toISOString().slice(0, 16)
}

describe('nextRun', () => {
  it('reads the presets, in UTC', () => {
    expect(next('17 3 * * *', '2026-12-22T03:16:59Z')).toBe('2026-12-22T03:17')
    expect(next('17 3 * * *', '2026-12-22T03:17:00Z')).toBe('2026-12-23T03:17')
    expect(next('17 */6 * * *', '2026-12-22T06:30:00Z')).toBe('2026-12-22T12:17')
    expect(next('17 * * * *', '2026-12-31T23:20:00Z')).toBe('2027-01-01T00:17')
  })
  it('reads lists, ranges, steps, names and shorthands', () => {
    expect(next('0 9-17/4 * * mon-fri', '2026-12-25T13:30:00Z')).toBe('2026-12-25T17:00') // a Friday
    expect(next('0 9-17/4 * * mon-fri', '2026-12-25T17:00:00Z')).toBe('2026-12-28T09:00')
    expect(next('5,35 2 1 jan,JUL *', '2026-12-22T00:00:00Z')).toBe('2027-01-01T02:05')
    expect(next('30/10 4 * * *', '2026-12-22T04:41:00Z')).toBe('2026-12-22T04:50')
    expect(next('@weekly', '2026-12-22T00:00:00Z')).toBe('2026-12-27T00:00')
  })
  it('takes either day when a date and a weekday are given, as cron does', () => {
    expect(next('0 0 13 * 5', '2026-12-22T00:00:00Z')).toBe('2026-12-25T00:00')
    expect(next('0 0 13 * 5', '2026-12-08T00:00:00Z')).toBe('2026-12-11T00:00')
    expect(next('0 0 13 * *', '2026-12-22T00:00:00Z')).toBe('2027-01-13T00:00')
  })
  it('finds the 29th of February, and nothing on the 31st of it', () => {
    expect(next('0 0 29 2 *', '2026-12-22T00:00:00Z')).toBe('2028-02-29T00:00')
    expect(next('0 0 31 2 *', '2026-12-22T00:00:00Z')).toBeNull()
  })
  it('says nothing for what it cannot read', () => {
    for (const cron of ['', 'off', '@every 1h', '61 * * * *', '* * * *', '5-1 * * * *', '*/0 * * * *', '0 0 * * 7']) {
      expect(nextRun(cron, at('2026-12-22T00:00:00Z'))).toBeNull()
    }
    expect(nextRun(undefined, 0)).toBeNull()
  })
})

describe('a schedule in words', () => {
  it('knows the presets', () => {
    expect(presetOf(' 17 3 * * * ')).toBe('daily')
    expect(presetOf(undefined)).toBe('off')
    expect(presetOf('0 3 * * 1')).toBe('custom')
  })
  it('gives the time of day where it is read', () => {
    const local = new Date('2026-12-22T03:17:00Z')
    const clock = `${String(local.getHours()).padStart(2, '0')}:${String(local.getMinutes()).padStart(2, '0')}`
    expect(scheduleWords('17 3 * * *', at('2026-12-22T00:00:00Z'))).toBe(`Every day at ${clock}`)
    expect(scheduleWords('17 */6 * * *')).toBe('Every 6 hours')
    expect(scheduleWords('0 3 * * 1')).toBe('Mondays at 03:00 UTC')
    expect(scheduleWords('@daily')).toBe('Daily at 00:00 UTC')
    expect(scheduleWords('30 1,13 * * 1-5')).toBe('30 1,13 * * 1-5 UTC')
    expect(scheduleWords(undefined)).toBe('Off')
  })
})
