import { keepPreviousData, useInfiniteQuery, useQueryClient } from '@tanstack/react-query'
import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { Button } from '@/components/ui/Button'
import { EmptyState, PageError } from '@/components/ui/EmptyState'
import { SearchField } from '@/components/ui/SearchField'
import { Skeleton } from '@/components/ui/Skeleton'
import { api } from '@/lib/api'
import { count } from '@/lib/format'
import { useKept } from '@/lib/kept'
import { keys } from '@/lib/queries'
import type { RedisKey } from '@/lib/types'
import { useFailure } from '@/lib/useFailure'
import { BackLine, overLine, Reload, Split, TopLine } from './DataFrame'
import type { HeldEdits } from './held'
import { KeyList } from './KeyList'
import { listKeys } from './listKeys'
import { useNarrow, type DataPlace } from './place'
import { refusal } from './problem'
import { AddKeyDialog } from './RedisDialogs'
import { RedisKeyView } from './RedisKeyView'
import { addressHex, inOrder, keyAddress, keyPattern } from './redisKeys'

const NONE: RedisKey[] = []

/** Browse, for Redis and Valkey: the keys, found by a part of their name, and what the open one holds. */
export function RedisBrowse({ of, place, held, canEdit }: { of: { projectId: string; serviceId: string; envId: string }; place: DataPlace; held: HeldEdits; canEdit: boolean }) {
  const { serviceId, envId } = of
  const qc = useQueryClient()
  const narrow = useNarrow()
  const [typed, setTyped] = useKept(`keys:${serviceId}:${envId}`, '')
  const [adding, setAdding] = useState(false)
  const [pattern, setPattern] = useState(() => keyPattern(typed))
  useEffect(() => {
    const t = setTimeout(() => setPattern(keyPattern(typed)), 250)
    return () => clearTimeout(t)
  }, [typed])

  // SCAN, never KEYS, which would hold up everyone else; it answers in no order.
  const found = useInfiniteQuery({
    queryKey: keys.redisKeys(serviceId, envId, pattern),
    queryFn: ({ pageParam }) => api.dbKeys(serviceId, envId, { pattern, cursor: pageParam, limit: 300 }),
    initialPageParam: '0',
    getNextPageParam: (last) => (last.cursor === '0' ? undefined : last.cursor),
    placeholderData: keepPreviousData,
  })
  const failure = useFailure(found)
  const { data, hasNextPage, isFetching, fetchNextPage } = found
  const all = useMemo(() => (data ? inOrder([...new Map(data.pages.flatMap((p) => p.keys).map((k) => [k.hex, k])).values()]) : NONE), [data])
  const total = data?.pages.at(-1)?.total ?? 0
  const current = pattern === keyPattern(typed) && !found.isPlaceholderData
  const more = useCallback(() => {
    if (!isFetching) void fetchNextPage()
  }, [fetchNextPage, isFetching])

  // A key's edits are held under its type and its bytes.
  const edited = useMemo(() => new Set(Object.keys(held.edits).map((id) => id.split(' ')[1])), [held.edits])

  // The first key opens by itself, and stays open while others are looked for.
  const [opened, setOpened] = useState<string>()
  const [deleted, setDeleted] = useState<string>()
  if (opened === undefined && all.length > 0) setOpened(keyAddress(all[0]))
  const open = place.open ?? (narrow ? undefined : [place.last, opened].find((k) => k !== undefined && k !== deleted))
  // Enter may come before its answer: the first key opens once that is there.
  const eager = useRef<string>(undefined)
  useEffect(() => {
    if (eager.current !== typed || !current || (all.length === 0 && hasNextPage)) return
    eager.current = undefined
    if (all[0]) place.go({ view: 'browse', open: keyAddress(all[0]) }, narrow)
  }, [all, current, hasNextPage, narrow, place, typed])
  /** The one after it opens, so that several can be deleted one after the other. */
  const onDeleted = () => {
    const at = all.findIndex((k) => keyAddress(k) === open)
    const next = narrow || at < 0 ? undefined : (all[at + 1] ?? all[at - 1])
    setDeleted(open)
    place.go({ view: 'browse', open: next && keyAddress(next) })
  }
  const reload = () => void qc.invalidateQueries({ queryKey: keys.database(serviceId, envId) })

  if (failure) return <PageError page className={overLine} error={failure} message={refusal(failure)} onRetry={() => found.refetch()} />
  const n = pattern === '*' ? total : all.length
  const words = n > 0 && `${pattern !== '*' && hasNextPage ? 'more than ' : ''}${count(n)} ${n === 1 ? 'key' : 'keys'}`
  return (
    <>
      <TopLine>
        {narrow && open !== undefined && <BackLine name={open} onBack={() => place.go({ view: 'browse' })} />}
        <span className="min-w-0 flex-1" />
        {!(narrow && open !== undefined) && (
          <>
            {words && !narrow && <span className="shrink-0 px-2 text-caption text-fg-muted tabular-nums animate-fade-in">{words}</span>}
            {!narrow && <Reload busy={isFetching} onReload={reload} />}
            {canEdit && (
              <Button className="ml-1" onClick={() => setAdding(true)}>
                Add Key
              </Button>
            )}
          </>
        )}
      </TopLine>
      {data && total === 0 ? (
        <EmptyState className="h-full" title="No keys yet" />
      ) : (
        <Split
          wide
          list={
            <div
              className="flex h-full flex-col"
              onKeyDown={(e) => {
                if (e.key !== 'Enter' || current) return listKeys(e, '[data-key]', !narrow)
                eager.current = typed
                setPattern(keyPattern(typed))
              }}
            >
              <div className="shrink-0 pr-3 pb-2 pl-5">
                <SearchField label="Search keys" placeholder="Search, or user:*" value={typed} onChange={setTyped} />
              </div>
              {!data ? (
                <div role="status" aria-label="Loading" className="pr-3 pl-5 animate-appear">
                  {['w-40', 'w-28', 'w-36', 'w-44', 'w-32', 'w-40'].map((w, i) => (
                    <span key={i} className="flex h-9 items-center px-3.5">
                      <Skeleton className={`h-2.5 ${w}`} />
                    </span>
                  ))}
                </div>
              ) : all.length === 0 && !hasNextPage ? (
                <p className="px-8.5 py-2 text-body text-fg-muted">No key matches</p>
              ) : (
                <KeyList key={pattern} projectId={of.projectId} keys={all} edited={edited} open={open} more={hasNextPage} onMore={more} />
              )}
            </div>
          }
        >
          {open !== undefined && <RedisKeyView key={open} of={of} address={open} held={held} canEdit={canEdit} narrow={narrow} onDeleted={onDeleted} />}
        </Split>
      )}
      <AddKeyDialog open={adding} onOpenChange={setAdding} serviceId={serviceId} envId={envId} onAdded={(name) => place.go({ view: 'browse', open: keyAddress({ hex: addressHex(name), key: { kind: 'text', text: name, bytes: name.length } }) }, narrow)} />
    </>
  )
}
