// Backup schedules. A schedule is a cron expression in UTC; the presets cover what most people want,
// and any other expression is still accepted as "custom".
import { describeSchedule, nextRun as nextTime } from './cron'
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
    const words = describeSchedule(spelled(cron))
    return words.charAt(0).toUpperCase() + words.slice(1)
  }
  const label = SCHEDULE_PRESETS.find((p) => p.id === id)!.label
  const at = id === 'daily' ? nextRun(cron, now) : null
  return at ? `${label} at ${clockTime(new Date(at).toISOString(), { seconds: false })}` : label
}

const ALIASES: Record<string, string> = {
  '@hourly': '0 * * * *',
  '@daily': '0 0 * * *',
  '@midnight': '0 0 * * *',
  '@weekly': '0 0 * * 0',
  '@monthly': '0 0 1 * *',
  '@yearly': '0 0 1 1 *',
  '@annually': '0 0 1 1 *',
}
const spelled = (cron = ''): string => ALIASES[cron.trim().toLowerCase()] ?? cron.trim()

/** When a schedule runs next after `from`, in ms; null when it never does or cannot be read. */
export const nextRun = (cron: string | undefined, from: number): number | null => nextTime(spelled(cron), new Date(from))?.getTime() ?? null
