import { describe, expect, it } from 'vitest'
import { presetOf, scheduleWords } from './backupSchedule'

const at = (iso: string) => Date.parse(iso)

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
