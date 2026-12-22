import { count, duration, latency, megabytes, percent, pluralize } from '@/lib/format'
import type { Monitor } from '@/lib/types'

interface Metric {
  label: string
  /** What the threshold is in. */
  unit?: string
  /** What exactly is measured, where the label could mean two things. */
  hint?: string
  /** What someone who adds one most likely wants to hear about. */
  usual: { threshold: string; comparison?: 'below' }
  most?: number
}

/** What an alert can watch (monitorMetrics in internal/server/alerts.go), in the order it is offered. */
export const METRICS: Record<string, Metric> = {
  cpu_percent: { label: 'CPU', unit: '%', hint: 'Of one processor, all replicas together: two busy ones are 200%.', usual: { threshold: '80' } },
  memory_percent: { label: 'Memory in %', unit: '%', hint: 'Of its memory limit, or of the server’s memory without one.', usual: { threshold: '90' }, most: 100 },
  memory_mb: { label: 'Memory in MB', unit: 'MB', hint: 'All replicas together.', usual: { threshold: '' } },
  restarts: { label: 'Restarts', usual: { threshold: '2' } },
  http_error_rate: { label: 'Failed requests', unit: '%', hint: 'Those answered with a 5xx status.', usual: { threshold: '5' }, most: 100 },
  http_p95_ms: { label: 'Response time', unit: 'ms', hint: '95 of 100 requests are answered faster.', usual: { threshold: '1000' } },
  http_requests: { label: 'Requests a minute', hint: 'On average.', usual: { threshold: '1', comparison: 'below' } },
}

/** One of these is measured over its minutes; anything else has to stay past the threshold all that time. */
export const isWindowed = (metric: string): boolean => metric === 'restarts' || metric.startsWith('http_')

type Watch = Pick<Monitor, 'metric' | 'comparison' | 'threshold'>

/** What an alert watches for: "CPU above 80%". The server names a monitor the same way (monitorName). */
export function alertText({ metric, comparison, threshold: n }: Watch): string {
  const more = `${comparison === 'below' ? 'Fewer' : 'More'} than ${n}`
  switch (metric) {
    case 'cpu_percent':
      return `CPU ${comparison} ${n}%`
    case 'memory_mb':
      return `Memory ${comparison} ${n} MB`
    case 'memory_percent':
      return `Memory ${comparison} ${n}%`
    case 'restarts':
      return `${more} ${n === 1 ? 'restart' : 'restarts'}`
    case 'http_error_rate':
      return `Failed requests ${comparison} ${n}%`
    case 'http_p95_ms':
      return `Response time ${comparison} ${n} ms`
    case 'http_requests':
      return `${more} ${n === 1 ? 'request' : 'requests'} a minute`
  }
  return `${metric} ${comparison} ${n}`
}

/** For how long: "for 5 min", or "in 30 min" for what is counted over that time. */
export const alertSpan = ({ metric, durationMinutes }: Pick<Monitor, 'metric' | 'durationMinutes'>): string =>
  `${isWindowed(metric) ? 'in' : 'for'} ${duration(durationMinutes * 60_000)}`

/** The name someone gave it; not one that only repeats what it watches for, as they once were ("cpu_percent above 80"). */
export const givenName = (m: Watch & Pick<Monitor, 'name'>): string | undefined =>
  m.name === alertText(m) || /^[a-z0-9_]+ (above|below) [\d.e+-]+$/.test(m.name) ? undefined : m.name

/** What was measured, in its unit: "93%", "1.3 s". */
export function metricText(metric: string, value: number): string {
  switch (metric) {
    case 'cpu_percent':
    case 'memory_percent':
    case 'http_error_rate':
      return percent(value)
    case 'memory_mb':
      return megabytes(value)
    case 'restarts':
      return pluralize(value, 'restart')
    case 'http_p95_ms':
      return latency(value)
    case 'http_requests':
      return `${count(Math.round(value))} a minute`
  }
  return String(value)
}
