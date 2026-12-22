import { keepPreviousData, useQuery } from '@tanstack/react-query'
import { useNavigate } from '@tanstack/react-router'
import { Download, Layers } from 'lucide-react'
import { useMemo, useState, useSyncExternalStore, type ReactNode } from 'react'
import { Button } from '@/components/ui/Button'
import { EmptyState, PageError } from '@/components/ui/EmptyState'
import { MenuCheckItem, MenuItem, MenuSeparator } from '@/components/ui/Menu'
import { Skeleton } from '@/components/ui/Skeleton'
import { api, errorMessage, isApiError } from '@/lib/api'
import { cn } from '@/lib/cn'
import { useMediaQuery } from '@/lib/mediaQuery'
import { keys } from '@/lib/queries'
import { DownloadDialog } from './DownloadDialog'
import { Histogram } from './Histogram'
import { type Column, lineOf, messageOf } from './line'
import { LineDetail } from './LineDetail'
import { LineFeed, type FeedSource } from './lineFeed'
import { Lines } from './Lines'
import { useLook } from './look'
import { fieldsIn, narrowed, valuesIn, type Vocabulary, wordsIn } from './query'
import { backMs, isBack, readSpan, spanName } from './range'
import { RangeButton } from './RangeButton'
import { SearchField } from './SearchField'
import { More, Toolbar } from './Toolbar'

/** Where someone is in the lines, as the address says it: a search, its span, the open line. */
export interface Place {
  q?: string
  from?: string
  until?: string
  log?: number
}

/** `push`: a step of its own in the browser's history, so Back undoes it. */
export type Go = (patch: Partial<Place>, push?: boolean) => void

const HOUR = 3_600_000

const source = (projectId: string, envId: string, serviceId: string | undefined): FeedSource => ({
  page: (p) => api.logs(projectId, envId, { ...p, services: serviceId ? [serviceId] : undefined }),
  line: async (id) => {
    try {
      return (await api.logContext(projectId, envId, id, 1)).entries.find((l) => l.id === id)
    } catch (e) {
      if (isApiError(e) && e.status === 404) return undefined
      throw e
    }
  },
})

/**
 * The lines of a project's environment, or of one of its services (experience.md, "Logs"): a search,
 * how much was written when, and the lines themselves, as wide as the window. A line opens beside them.
 */
export function LogStream({
  projectId,
  envId,
  service,
  services,
  replicas,
  place,
  go,
  lead,
  name,
}: {
  projectId: string
  envId: string
  /** The one service it shows. */
  service?: { id: string; name: string }
  /** The names of all of them, where it shows more than one; the lines wait for them, for their column. */
  services?: string[]
  /** Something here runs more than once. */
  replicas: boolean
  place: Place
  go: Go
  /** What else can be shown here: stands before the search. */
  lead?: ReactNode
  /** What a downloaded file is called. */
  name: string
}) {
  const navigate = useNavigate()
  const q = place.q ?? ''
  const chosen = readSpan(place.from, place.until)
  // An open line stays in sight: another search begins where it is.
  const begin = () => new LineFeed(source(projectId, envId, service?.id), { q, ...chosen, at: place.log })
  const asked = [q, chosen?.from, chosen?.until].join('\n')
  const [feed, setFeed] = useState(begin)
  const [made, setMade] = useState(asked)
  if (made !== asked) {
    setMade(asked)
    setFeed(begin())
  }
  const state = useSyncExternalStore(feed.subscribe, feed.get)
  // The lines of the search before stay until the next ones are there.
  const [seen, setSeen] = useState({ feed, state })
  if (state.status === 'ready' && seen.state !== state) setSeen({ feed, state })
  const busy = state.status === 'loading' && seen.state.status === 'ready'
  const view = busy ? seen : { feed, state }

  const [look, setLook] = useLook()
  const [download, setDownload] = useState(false)
  const beside = useMediaQuery('(min-width: 64rem)')
  const records = view.state.lines
  const lines = useMemo(() => records.map(lineOf), [records])
  const words = useMemo(() => wordsIn(view.feed.query.q), [view.feed])
  const showReplica = replicas && (service ? look.ownReplica : look.replica)
  const longest = Math.max(4, ...(services ?? []).map((s) => s.length))
  const columns = useMemo(
    () => [
      ...(!service && look.service ? [{ id: 'service', width: `${Math.min(longest, 20)}ch` } satisfies Column] : []),
      ...(showReplica ? [{ id: 'replica', width: '3ch' } satisfies Column] : []),
    ],
    [service, look.service, showReplica, longest],
  )

  const attributes = useQuery({ queryKey: keys.logAttributes(projectId, envId), queryFn: () => api.logAttributes(projectId, envId), enabled: !service, staleTime: 60_000 })
  const vocabulary = useMemo(
    (): Vocabulary => ({
      services: services ?? [],
      fields: () => [...new Set([...(attributes.data?.attributes ?? []), ...fieldsIn(feed.get().lines)])].sort(),
      valuesOf: (field) => valuesIn(feed.get().lines, field),
    }),
    [services, attributes.data, feed],
  )

  const { from, until } = view.state
  const found = view.feed.query.q
  const steps = beside ? 120 : 60
  const histogram = useQuery({
    queryKey: keys.logHistogram(projectId, envId, service?.id, found, from, until, steps),
    queryFn: () => api.logHistogram(projectId, envId, { q: found, from, until, steps, services: service && [service.id] }),
    enabled: records.length > 0,
    placeholderData: keepPreviousData,
    refetchInterval: () => {
      if (until) return false
      return (isBack(from) ? backMs(from) : Date.now() - Date.parse(from)) <= 6 * HOUR ? 10_000 : 60_000
    },
    meta: { silent: true },
  })
  const bars = useMemo(
    () => histogram.data?.buckets.map((b) => ({ ts: b.ts, total: b.error + b.warn + b.info + b.debug, errors: b.error })),
    [histogram.data],
  )

  const open = place.log
  const message = useMemo(() => (open === undefined ? [] : messageOf(records, open)), [records, open])
  const link = (id: number) => {
    const at = service ? `/projects/${projectId}?env=${envId}&service=${service.id}&tab=logs` : `/projects/${projectId}/logs?env=${envId}`
    return `${window.location.origin}${at}&log=${id}`
  }

  const status = !service && !services ? 'loading' : view.state.status
  return (
    <div className="relative flex h-full flex-col">
      <Toolbar
        lead={lead}
        search={<SearchField value={q} onSearch={(next) => go({ q: next || undefined })} placeholder="Search" vocabulary={vocabulary} busy={busy} />}
      >
        <RangeButton span={{ from, until }} chosen={!!chosen} onChange={(s) => go({ from: s?.from, until: s?.until, log: undefined })} />
        <More>
          <MenuItem icon={<Download />} disabled={records.length === 0} onSelect={() => setDownload(true)}>
            Download…
          </MenuItem>
          {service && (
            <MenuItem icon={<Layers />} onSelect={() => void navigate({ to: '/projects/$projectId/logs', params: { projectId }, search: { env: envId, q: place.q, from: place.from, until: place.until, log: open } })}>
              Show All Services
            </MenuItem>
          )}
          <MenuSeparator />
          <MenuCheckItem checked={look.wrap} onChange={(wrap) => setLook({ wrap })}>
            Wrap Lines
          </MenuCheckItem>
          {!service && (
            <MenuCheckItem checked={look.service} onChange={(on) => setLook({ service: on })}>
              Service
            </MenuCheckItem>
          )}
          {replicas && (
            <MenuCheckItem checked={showReplica} onChange={(on) => setLook(service ? { ownReplica: on } : { replica: on })}>
              Replica
            </MenuCheckItem>
          )}
          <MenuCheckItem checked={look.fields} onChange={(on) => setLook({ fields: on })}>
            Fields
          </MenuCheckItem>
        </More>
      </Toolbar>

      <div className="mt-5 h-15 shrink-0 px-5">
        {status === 'ready' && records.length > 0 && <Histogram bars={bars} what="line" onPick={(s) => go({ ...s, log: undefined }, true)} />}
      </div>

      <div className="mt-5 flex min-h-0 flex-1">
        {status === 'loading' ? (
          <LineShapes stacked={columns.length > 0} />
        ) : status === 'failed' ? (
          <Failed error={view.state.error} onRetry={view.feed.retry} onClear={q ? () => go({ q: undefined }) : undefined} />
        ) : records.length === 0 ? (
          <Nothing searched={!!found} chosen={!!chosen} go={go} />
        ) : (
          <Lines
            key={view.feed.id}
            label={service ? `Output of ${service.name}` : 'Logs'}
            lines={lines}
            columns={columns}
            wrap={look.wrap}
            fields={look.fields}
            brief
            words={words}
            start={view.state.start === undefined ? undefined : String(view.state.start)}
            selected={open === undefined ? null : String(open)}
            onSelect={(key) => go({ log: key === null ? undefined : Number(key) }, key !== null && open === undefined)}
            onOlder={view.state.older ? view.feed.older : undefined}
            onNewer={view.state.newer ? view.feed.newer : undefined}
            onNewest={view.feed.newest}
            onReading={view.feed.reading}
            note={view.state.lost ? 'Reconnecting' : undefined}
          />
        )}
        {open !== undefined && (
          <LineDetail
            key={open}
            projectId={projectId}
            envId={envId}
            id={open}
            message={message}
            service={service?.id}
            replicas={replicas}
            link={link(open)}
            // One service without a search shows them right beside.
            around={!service || !!q || !beside}
            onOpen={(id) => go({ log: id })}
            onFilter={(filter) => go({ q: narrowed(q, filter) })}
            onAll={q || chosen ? () => go({ q: undefined, from: undefined, until: undefined }) : undefined}
            onClose={() => go({ log: undefined })}
          />
        )}
      </div>

      <DownloadDialog
        open={download}
        onClose={() => setDownload(false)}
        name={name}
        span={spanName({ from, until })}
        total={bars?.reduce((n, b) => n + b.total, 0)}
        page={(before) => api.logs(projectId, envId, { q: found, from, until, before, limit: 1000, services: service && [service.id] })}
      />
    </div>
  )
}

/** Lines on their way. `stacked`: on a phone each has words of its own above it. */
export function LineShapes({ stacked = false }: { stacked?: boolean }) {
  return (
    <div role="status" aria-label="Loading" className="flex-1 overflow-hidden px-5 animate-appear">
      {Array.from({ length: 12 }, (_, i) => (
        <div key={i} className={cn('flex h-6 items-center gap-4', stacked && 'max-sm:h-12 max-sm:flex-col max-sm:items-start max-sm:justify-center max-sm:gap-2.5')}>
          <Skeleton className={cn('h-2.5 w-14 shrink-0', stacked && 'max-sm:w-24')} />
          <Skeleton className={cn('h-2.5 max-w-full', ['w-1/2', 'w-2/3', 'w-1/3', 'w-3/5'][i % 4])} />
        </div>
      ))}
    </div>
  )
}

function Nothing({ searched, chosen, go }: { searched: boolean; chosen: boolean; go: Go }) {
  return (
    <EmptyState
      className="flex-1 pb-48"
      title={searched ? 'Nothing matches' : chosen ? 'Nothing was written then' : 'Nothing written yet'}
      action={
        searched ? (
          <Button onClick={() => go({ q: undefined })}>Clear Search</Button>
        ) : (
          chosen && <Button onClick={() => go({ from: undefined, until: undefined })}>Show the Newest</Button>
        )
      }
    />
  )
}

/** The server did not answer, or the search is not one it can read. */
export function Failed({ error, onRetry, onClear }: { error: unknown; onRetry: () => void; onClear?: () => void }) {
  if (onClear && isApiError(error) && error.status >= 400 && error.status < 500) {
    return <EmptyState className="flex-1 pb-48" title="This search cannot be read" description={errorMessage(error)} action={<Button onClick={onClear}>Clear Search</Button>} />
  }
  return <PageError className="flex-1 pb-48" message={errorMessage(error)} onRetry={onRetry} />
}
