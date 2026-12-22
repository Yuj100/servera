import { count } from './format'
import type { Domain } from './types'

/** The windows a domain's rate limit is set in (ADR 0063). */
export const RATE_WINDOWS = [
  { seconds: 1, label: 'second', short: 's' },
  { seconds: 60, label: 'minute', short: 'min' },
  { seconds: 3600, label: 'hour', short: 'hr' },
]

/** A domain's rate limit in a few characters: "100/min". */
export function rateLimitLabel(rl: NonNullable<Domain['rateLimit']>) {
  const w = RATE_WINDOWS.find((x) => x.seconds === rl.windowSeconds)
  return `${count(rl.requests)}/${w ? w.short : `${rl.windowSeconds}s`}`
}
