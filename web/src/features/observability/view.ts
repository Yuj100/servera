import { queryOptions } from '@tanstack/react-query'
import { api } from '@/lib/api'
import { keys } from '@/lib/queries'
import type { ObsMetric, SeriesResult, UUID } from '@/lib/types'
import { finished, stepMs } from './chart'
import { METRICS } from './metrics'

/** What everything on Health shares: where it looks, how far back, and how it tells services apart. */
export interface View {
  projectId: UUID
  envId: UUID
  hours: number
  /** The services there are; one alone needs no telling apart. */
  names: Map<UUID, string>
  /** The colour of a service's lines, by its place in the project, and of its volumes'. */
  slotOf: (id: string) => number
  /** The service something is about: the service itself, or the one a volume belongs to. */
  serviceOf: (id: string) => string
  /** The services whose lines are shown; none chosen is all of them. */
  chosen: string[]
}

/** Health is always live. Where a step is an hour, a minute more or less is not seen. */
export const every = (hours: number) => (hours > 24 ? 60_000 : 15_000)

export const seriesQuery = ({ projectId, envId, hours }: Pick<View, 'projectId' | 'envId' | 'hours'>, metric: ObsMetric, services?: UUID[]) =>
  queryOptions({
    queryKey: keys.observability(projectId, envId, metric, `${hours}h`, services),
    queryFn: () => api.observability(projectId, envId, metric, `${hours}h`, services),
  })

export interface Drawn {
  times: string[]
  step: number
  /** From when to when the chart reaches: all of the range, also where less was kept. */
  span?: [number, number]
  series: Array<{ id: string; name: string; values: Array<number | null> }>
}

/** An answer as its chart draws it, in the unit it is read in; without the lines that would say nothing. */
export function drawnOf(r: SeriesResult, metric: ObsMetric, hours: number): Drawn {
  const { summed, http, scale = 1 } = METRICS[metric]
  const times = r.times ?? []
  const last = Date.parse(times.at(-1) ?? '')
  const series = r.series.map((s) => ({ ...s, values: (summed ? finished(s.values) : s.values).map((v) => (v == null ? null : v * scale)) }))
  // Where requests are counted, a service nobody asked has a zero for every step.
  const says = (v: number | null) => v != null && (!(summed && http) || v > 0)
  return { times, step: stepMs(r.step), span: last ? [last - hours * 3_600_000, last] : undefined, series: series.filter((s) => s.values.some(says)) }
}
