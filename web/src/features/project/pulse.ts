import { useQuery } from '@tanstack/react-query'
import { createContext, useMemo } from 'react'
import { api } from '@/lib/api'
import { keys } from '@/lib/queries'
import type { SeriesResult, UUID } from '@/lib/types'

/** The requests a service answered in each minute of the last hour, oldest first. */
export type Pulse = number[]

export const PulseContext = createContext<Map<UUID, Pulse>>(new Map())

const RANGE = '1h'

export function pulses(requests: SeriesResult | undefined): Map<UUID, Pulse> {
  const out = new Map<UUID, Pulse>()
  for (const s of requests?.series ?? []) {
    // The minute still running holds part of its requests: it would always look like a drop.
    const values = (s.values ?? []).slice(0, -1).map((v) => v ?? 0)
    if (values.length > 1 && values.some((v) => v > 0)) out.set(s.id, values)
  }
  return out
}

/** The pulse of every service of an environment, read twice a minute while the page is looked at. */
export function usePulses(projectId: UUID, envId: UUID, on: boolean): Map<UUID, Pulse> {
  const requests = useQuery({
    queryKey: keys.observability(projectId, envId, 'requests', RANGE),
    queryFn: () => api.observability(projectId, envId, 'requests', RANGE),
    enabled: on,
    refetchInterval: 30_000,
    staleTime: 20_000,
  })
  return useMemo(() => pulses(requests.data), [requests.data])
}
