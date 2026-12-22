import { keepPreviousData, useQueries, useQuery } from '@tanstack/react-query'
import { useCallback, useEffect, useState } from 'react'
import { api } from '@/lib/api'
import { keys } from '@/lib/queries'
import type { DBFilter, DBRowsPage } from '@/lib/types'
import type { Sort } from './filters'
import { PAGE, plain, rowsToShow } from './rowView'

/** Scrolling rests for this long before rows that were not read yet are asked for. */
const REST = 90

/** The rows of a table, read a page at a time for the part of it that is on the screen. */
export function useRows({ serviceId, envId, table, sort, filters }: { serviceId: string; envId: string; table: string; sort: Sort | undefined; filters: DBFilter[] }) {
  const [shown, setShown] = useState<[number, number]>([0, 0]) // the first and last page on the screen
  const [rested, setRested] = useState(shown)
  const [end, setEnd] = useState<number>()
  useEffect(() => {
    const t = setTimeout(() => setRested(shown), REST)
    return () => clearTimeout(t)
  }, [shown])

  const page = (n: number) => ({
    queryKey: keys.dbRows(serviceId, envId, table, n * PAGE, sort, filters),
    queryFn: () => api.dbRows(serviceId, envId, { table, offset: n * PAGE, limit: PAGE, sort: sort?.column, desc: sort?.desc, filters, count: n === 0 ? undefined : false }).then(plain),
  })
  // The first page has the columns and the count, so it is always held; another order or filter shows
  // the rows from before until its own arrive.
  const first = useQuery({ ...page(0), placeholderData: keepPreviousData })
  const fresh = first.data && !first.isPlaceholderData
  const wanted: number[] = []
  if (fresh && first.data.rows.length === PAGE) for (let n = Math.max(1, shown[0]); n <= shown[1]; n++) wanted.push(n)
  const rest = useQueries({
    queries: wanted.map((n) => ({ ...page(n), staleTime: 30_000, enabled: n >= rested[0] && n <= rested[1] })),
  })
  const pages = new Map<number, DBRowsPage>()
  if (first.data) pages.set(0, first.data)
  rest.forEach((r, i) => r.data && pages.set(wanted[i], r.data))

  let reached = 0
  let short: number | undefined
  for (const [n, p] of pages) {
    if (p.rows.length === PAGE) reached = Math.max(reached, (n + 1) * PAGE)
    else short = Math.min(short ?? Infinity, n * PAGE + p.rows.length)
  }
  // Where the rows end is known once a page came back short, and stays known when it is out of sight.
  const [question, setQuestion] = useState({ sort, filters })
  if (question.sort !== sort || question.filters !== filters) {
    setQuestion({ sort, filters })
    setEnd(undefined)
  } else if (fresh && short !== undefined && short !== end) setEnd(short)

  const { rows, sure } = first.data
    ? rowsToShow({ total: first.data.total, exact: first.data.exact, filtered: filters.length > 0, end: fresh ? (short ?? end) : undefined, reached })
    : { rows: 0, sure: true }

  const show = useCallback((from: number, to: number) => {
    const next: [number, number] = [Math.floor(from / PAGE), Math.max(0, Math.floor((to - 1) / PAGE))]
    setShown((s) => (s[0] === next[0] && s[1] === next[1] ? s : next))
  }, [])

  return {
    first,
    pages,
    rows,
    sure,
    /** Rows from before stand in for the ones asked for. */
    waiting: first.isPlaceholderData,
    busy: first.isFetching || rest.some((r) => r.isFetching),
    problem: first.error ?? rest.find((r) => r.error)?.error ?? null,
    show,
  }
}
