import { describe, expect, it } from 'vitest'
import { CRON_PRESETS } from '@/lib/cron'
import { localTime, presets, readSchedule } from './schedule'

/** A moment on a clock that is this many minutes behind UTC. */
const zone = (minutes: number) => ({ getTimezoneOffset: () => minutes }) as Date
const read = (text: string, minutes = 0) => readSchedule(text, zone(minutes))

describe('a schedule in words', () => {
  it.each([
    ['every 5 minutes', '*/5 * * * *', 'Every 5 minutes'],
    ['10m', '*/10 * * * *', 'Every 10 minutes'],
    ['every minute', '* * * * *', 'Every minute'],
    ['every half hour', '*/30 * * * *', 'Every 30 minutes'],
    ['hourly', '0 * * * *', 'Hourly'],
    ['every 60 minutes', '0 * * * *', 'Hourly'],
    ['every 6 hours', '0 */6 * * *', 'Every 6 hours'],
    ['daily', '0 3 * * *', 'Daily at 03:00'],
    ['every day at 9', '0 9 * * *', 'Daily at 09:00'],
    ['at 21:45', '45 21 * * *', 'Daily at 21:45'],
    ['9:30pm', '30 21 * * *', 'Daily at 21:30'],
    ['every night at midnight', '0 0 * * *', 'Daily at 00:00'],
    ['noon', '0 12 * * *', 'Daily at 12:00'],
    ['weekdays at 8.15', '15 8 * * 1-5', 'Weekdays at 08:15'],
    ['weekends', '0 3 * * 6,0', 'Weekends at 03:00'],
    ['every monday at 10 am', '0 10 * * 1', 'Mondays at 10:00'],
    ['on fridays', '0 3 * * 5', 'Fridays at 03:00'],
    ['tues at 6', '0 6 * * 2', 'Tuesdays at 06:00'],
    ['weekly', '0 3 * * 1', 'Mondays at 03:00'],
    ['monthly', '0 3 1 * *', 'Monthly on the 1st at 03:00'],
    ['on the 15th of the month at 7', '0 7 15 * *', 'Monthly on the 15th at 07:00'],
  ])('%s', (text, cron, name) => expect(read(text)).toEqual({ cron, name }))
  it.each([
    ['weekdays at 8', -60, '0 7 * * 1-5'],
    ['weekdays at 8', 300, '0 13 * * 1-5'],
    ['daily at 9', -330, '30 3 * * *'],
    ['weekdays at 0:30', -60, '30 23 * * 0-4'],
    ['weekdays at 22', 300, '0 3 * * 2-6'],
    ['weekends at 1', -180, '0 22 * * 5,6'],
    ['weekends at 22', 300, '0 3 * * 0,1'],
    ['sundays at 1', -180, '0 22 * * 6'],
    ['on the 15th at 1', -180, '0 22 14 * *'],
    ['on the 15th at 22', 300, '0 3 16 * *'],
  ])('%s, %i minutes behind UTC, is %s', (text, behind, cron) => {
    expect(read(text, behind)).toEqual({ cron, name: read(text)!.name })
  })
  it('is by UTC when it says so, and where cron could not say the day', () => {
    expect(read('weekdays at 8 utc', -60)).toEqual({ cron: '0 8 * * 1-5', name: 'Weekdays at 08:00', utc: true })
    expect(read('on the 1st at 1', -180)).toEqual({ cron: '0 1 1 * *', name: 'Monthly on the 1st at 01:00', utc: true })
    expect(read('on the 28th at 22', 300)).toEqual({ cron: '0 22 28 * *', name: 'Monthly on the 28th at 22:00', utc: true })
  })
})

it('takes what cron itself takes', () => {
  for (const cron of ['*/15 * * * *', '0 3 * * 1-5', '5,35 8-18 * * mon-fri', '0 0 1 jan *', '0 */2 * * *']) expect(read(cron, -60)).toMatchObject({ cron, name: cron })
  expect(read('0 3 * * 1-5', -60)?.utc).toBe(true)
  // Nobody's clock says other minutes.
  expect(read('*/15 * * * *', -60)?.utc).toBeUndefined()
  expect(readSchedule('@daily')?.cron).toBe('0 0 * * *')
})

it('says nothing to what is no schedule', () => {
  for (const text of ['', 'soon', 'every 7 minutes', 'every 0 minutes', '61 * * * *', '0 3 * * 7', '0 3 * mon *', '* * * *', 'at 25:00', '13pm', 'every blue moon', 'mongo', 'sunflower', 'su', '@soon', 'tz=europe/berlin 0 3 * * *']) expect(readSchedule(text)).toBeNull()
})

it('offers what Settings offers', () => {
  expect(presets(zone(0)).map((p) => p.cron)).toEqual(CRON_PRESETS.map(([, cron]) => cron))
  expect(presets(zone(-60)).map((p) => p.name)).toEqual(['Every 15 minutes', 'Hourly', 'Daily at 03:00', 'Mondays at 03:00'])
})

it('says the hour of the person’s own clock', () => {
  const daily = { cron: '0 3 * * *', name: '' }
  expect(localTime(daily, zone(-180))).toBe('06:00')
  expect(localTime(daily, zone(300))).toBe('22:00')
  expect(localTime(daily, zone(-330))).toBe('08:30')
  expect(localTime(daily, zone(0))).toBeUndefined()
  expect(localTime({ cron: '0 * * * *', name: '' }, zone(-180))).toBeUndefined()
})
