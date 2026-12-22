import { bytes, count, latency, percent } from '@/lib/format'
import type { ObsMetric } from '@/lib/types'
import type { Unit } from './chart'

/** How a metric is called and read. */
export interface Metric {
  name: string
  /** What its name leaves open, quieter beside it. */
  aside?: string
  unit: Unit
  /** From the server's unit to the one it is read in. */
  scale?: number
  format: (v: number) => string
  /** Counted over each step rather than measured in it. */
  summed?: true
  /** Measured where requests come in: a service without a domain has none of it, and a day is kept. */
  http?: true
  /** Said when there is nothing to draw. */
  empty: string
}

const NOTHING = 'Nothing measured'

export const METRICS: Record<ObsMetric, Metric> = {
  requests: { name: 'Requests', unit: 'count', format: count, summed: true, http: true, empty: 'No requests' },
  latency: { name: 'Response time', aside: 'p95', unit: 'ms', format: latency, http: true, empty: 'No requests' },
  errors: { name: 'Failed requests', aside: '5xx', unit: 'percent', format: percent, http: true, empty: 'No requests' },
  // All of one core is 100 %, as everywhere else.
  cpu: { name: 'CPU', unit: 'percent', scale: 100, format: percent, empty: NOTHING },
  memory: { name: 'Memory', unit: 'bytes', format: bytes, empty: NOTHING },
  disk: { name: 'Disk', unit: 'bytes', format: bytes, empty: NOTHING },
  egress: { name: 'Data sent', unit: 'bytes', format: bytes, summed: true, empty: NOTHING },
  ingress: { name: 'Data received', unit: 'bytes', format: bytes, summed: true, empty: NOTHING },
}
