// Backup schedules. A schedule is a cron expression in UTC; the presets cover what most people want,
// and any other expression is still accepted as "custom".
import { describeSchedule, nextRun } from './cron'
import { clockTime } from './format'

export const SCHEDULE_PRESETS = [
  { id: 'daily', label: 'Every day', cron: '17 3 * * *' },
  { id: 'six-hours', label: 'Every 6 hours', cron: '17 */6 * * *' },
  { id: 'hourly', label: 'Every hour', cron: '17 * * * *' },
  { id: 'off', label: 'Off', cron: '' },
] as const

export type SchedulePreset = (typeof SCHEDULE_PRESETS)[number]['id'] | 'custom'

export function presetOf(cron: string | undefined): SchedulePreset {
  return SCHEDULE_PRESETS.find((p) => p.cron === (cron ?? '').trim())?.id ?? 'custom'
}

/** "Every day at 06:17" in the time of whoever reads it, "Every 6 hours", "Mondays at 03:00 UTC". */
export function scheduleWords(cron: string | undefined, now = Date.now()): string {
  const id = presetOf(cron)
  if (id === 'custom') {
    const words = describeSchedule(cron ?? '')
    return words.charAt(0).toUpperCase() + words.slice(1)
  }
  const label = SCHEDULE_PRESETS.find((p) => p.id === id)!.label
  const at = id === 'daily' && cron ? nextRun(cron, new Date(now)) : undefined
  return at ? `${label} at ${clockTime(at.toISOString(), { seconds: false })}` : label
}
