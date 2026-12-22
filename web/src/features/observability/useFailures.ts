import { keepPreviousData, useQuery } from '@tanstack/react-query'
import { useMemo } from 'react'
import { api } from '@/lib/api'
import { keys } from '@/lib/queries'
import type { LogRecord, UUID } from '@/lib/types'
import { useFailure } from '@/lib/useFailure'
import { type Failure, failedLines, failedRequests, silentOnes, together } from './failures'
import { every, seriesQuery, type View } from './view'

const PAGE = 100
const ERRORS = '@level:error'

/**
 * The newest errors of every service. One that writes a page of them would hide the others, so they
 * are asked again without it; how many there are in all is then counted by the server.
 */
async function errorLines({ projectId, envId, hours, names }: View): Promise<Failure[]> {
  const from = `${hours}h`
  const lines: LogRecord[] = []
  const crowded = new Set<UUID>()
  let rest: UUID[] | undefined
  for (let round = 0; round < 5; round++) {
    const { entries } = await api.logs(projectId, envId, { q: ERRORS, from, services: rest, limit: PAGE })
    lines.push(...entries)
    if (entries.length < PAGE) break
    entries.forEach((e) => crowded.add(e.serviceId))
    rest = [...names.keys()].filter((id) => !crowded.has(id))
    if (!rest.length) break
  }
  const total = await Promise.all(
    [...crowded].map(async (id): Promise<[UUID, number]> => {
      const { buckets } = await api.logHistogram(projectId, envId, { q: ERRORS, from, services: [id], steps: 10 })
      return [id, buckets.reduce((n, b) => n + b.error, 0)]
    }),
  )
  return failedLines(lines, new Map(total))
}

export interface Failures {
  /** Whether everything has answered, or failed once. */
  settled: boolean
  failures: Failure[]
  /** The servers that did not answer. */
  silent: string[]
  /** Some of it could not be read, so having nothing here says nothing. */
  unread: boolean
  retry: () => Promise<unknown>
}

/** Why a query has nothing to show, from the first time it fails. */
const useUnread = (q: { data: unknown; error: unknown; failureReason: unknown }) => !!useFailure({ data: q.data, error: q.error ?? q.failureReason })

/** What went wrong in the span Health shows: requests that failed, errors that were written, servers that do not answer. */
export function useFailures(view: View, domains: boolean, enabled: boolean): Failures {
  const live = { refetchInterval: every(view.hours), placeholderData: keepPreviousData }
  const requests = useQuery({ ...seriesQuery(view, 'requests'), ...live, enabled: domains })
  const errors = useQuery({ ...seriesQuery(view, 'errors'), ...live, enabled: domains })
  const lines = useQuery({ queryKey: keys.failures(view.projectId, view.envId, `${view.hours}h`), queryFn: () => errorLines(view), ...live, enabled })
  const noRequests = useUnread(requests)
  const noErrors = useUnread(errors)
  const noLines = useUnread(lines)
  const found = useMemo(
    () => ({
      failures: together(requests.data && errors.data ? failedRequests(requests.data, errors.data) : [], lines.data ?? []),
      silent: silentOnes([...(requests.data?.warnings ?? []), ...(errors.data?.warnings ?? [])]),
    }),
    [requests.data, errors.data, lines.data],
  )
  const unread = noLines || (domains && (noRequests || noErrors))
  return {
    ...found,
    settled: (!lines.isPending || noLines) && (!domains || ((!requests.isPending || noRequests) && (!errors.isPending || noErrors))),
    unread,
    retry: () => Promise.all([noLines && lines.refetch(), domains && noRequests && requests.refetch(), domains && noErrors && errors.refetch()]),
  }
}
