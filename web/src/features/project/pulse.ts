import { useQueries } from '@tanstack/react-query'
import { createContext, useMemo } from 'react'
import { formats } from '@/features/observability/catalog'
import { api } from '@/lib/api'
import { keys } from '@/lib/queries'
import type { ObsMetric, SeriesResult, UUID } from '@/lib/types'

/** What a service did in the last hour, for its card: requests where it answers any, else its CPU. */
export interface Pulse {
  kind: 'requests' | 'cpu'
  /** One value a minute, oldest first; a minute without a sample is null. */
  values: Array<number | null>
  /** Now, in words: "38/min", "0.02 vCPU". */
  now: string
}

export const PulseContext = createContext<Map<UUID, Pulse>>(new Map())

const RANGE = '1h'
const METRICS: ObsMetric[] = ['requests', 'cpu']

/** The mean of the last `n` values that are there. */
function recent(values: Array<number | null>, n: number): number {
  const have = values.filter((v): v is number => v !== null).slice(-n)
  return have.length ? have.reduce((a, b) => a + b, 0) / have.length : 0
}

const rate = (perMinute: number) => {
  if (perMinute >= 1000) return `${(perMinute / 1000).toFixed(perMinute < 10_000 ? 1 : 0)}k/min`
  if (perMinute >= 1) return `${Math.round(perMinute)}/min`
  return `${Math.max(1, Math.round(perMinute * 60))}/hr`
}

export function pulses(requests: SeriesResult | undefined, cpu: SeriesResult | undefined): Map<UUID, Pulse> {
  const out = new Map<UUID, Pulse>()
  for (const s of cpu?.series ?? []) {
    const values = s.values ?? []
    if (values.filter((v) => v !== null).length > 1) out.set(s.id, { kind: 'cpu', values, now: formats.cpu(recent(values, 3)) })
  }
  for (const s of requests?.series ?? []) {
    // The minute still running holds part of its requests: it would always look like a drop.
    const values = (s.values ?? []).slice(0, -1)
    const total = values.reduce<number>((a, v) => a + (v ?? 0), 0)
    if (total > 0) out.set(s.id, { kind: 'requests', values, now: rate(recent(values, 5) || total / 60) })
  }
  return out
}

/** The pulse of every service of an environment, read twice a minute while the page is looked at. */
export function usePulses(projectId: UUID, envId: UUID, on: boolean): Map<UUID, Pulse> {
  const [requests, cpu] = useQueries({
    queries: METRICS.map((metric) => ({
      queryKey: keys.observability(projectId, envId, metric, RANGE),
      queryFn: () => api.observability(projectId, envId, metric, RANGE),
      enabled: on,
      refetchInterval: 30_000,
      staleTime: 20_000,
    })),
  })
  return useMemo(() => pulses(requests.data, cpu.data), [requests.data, cpu.data])
}
