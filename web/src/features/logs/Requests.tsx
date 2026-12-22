import { keepPreviousData, useQuery } from '@tanstack/react-query'
import { Check, Copy, Download } from 'lucide-react'
import { useMemo, useState, type ReactNode } from 'react'
import { Button } from '@/components/ui/Button'
import { EmptyState } from '@/components/ui/EmptyState'
import { IconButton } from '@/components/ui/IconButton'
import { MenuCheckItem, MenuItem, MenuSeparator } from '@/components/ui/Menu'
import { api } from '@/lib/api'
import { useCopy } from '@/lib/clipboard'
import { pluralize } from '@/lib/format'
import { keys } from '@/lib/queries'
import { useFailure } from '@/lib/useFailure'
import { Around, Detail, FactRow, Facts, Message } from './Detail'
import { saveFile } from './exportLines'
import { exactTime, firstLines, lineOf } from './line'
import { Lines } from './Lines'
import { Failed, LineShapes } from './LogStream'
import { useLook } from './look'
import { narrowed, wordsIn } from './query'
import { COLUMNS, facts, KEPT, matcher, merged, type Request, requestLine } from './request'
import { LineSearch } from './LineSearch'
import { More, Toolbar } from './Toolbar'

/**
 * What a service was asked through its domains (docs/guides/http-logs.md): the same lines as its
 * output, the newest at the end. The edge keeps the last few thousand in memory, so there is no span
 * to choose.
 */
export function Requests({
  projectId,
  envId,
  service,
  q,
  onSearch,
  open = null,
  onOpen,
  onLine,
  lead,
}: {
  projectId: string
  envId: string
  service: { id: string; name: string }
  q: string
  onSearch: (q: string) => void
  /** The request that is open, by its key. */
  open?: string | null
  onOpen: (key: string | null) => void
  /** Opens a line of the service's output. */
  onLine: (id: number) => void
  lead?: ReactNode
}) {
  // One that an address names may be any of those that are kept.
  const [limit, setLimit] = useState(open ? KEPT : 1000)
  const requests = useQuery({
    queryKey: keys.httpLogs(service.id, envId, limit),
    queryFn: async ({ client, queryKey }) => {
      const have = client.getQueryData<{ list: Request[]; more: boolean }>(queryKey)
      // Once the first are there only new ones are asked for, with a little of what is known: the
      // servers' clocks are not quite the same.
      const since = have?.list.length ? new Date(Date.parse(have.list[0].ts) - 5000).toISOString() : undefined
      const { entries, warnings } = await api.httpLogs(service.id, envId, since ? KEPT : limit, since)
      return { list: merged(have?.list ?? [], entries), more: since ? !!have?.more : entries.length === limit && limit < KEPT, silent: warnings?.length ?? 0 }
    },
    placeholderData: keepPreviousData,
    refetchInterval: 3000,
    meta: { silent: true },
  })
  const failure = useFailure(requests)
  const [look, setLook] = useLook()
  const all = requests.data?.list
  const lines = useMemo(() => (all ?? []).filter(matcher(q)).reverse().map(requestLine), [all, q])
  const words = useMemo(() => wordsIn(q).filter((w) => !/^[1-5]xx$/i.test(w)), [q])
  const current = open ? all?.find((r) => r.key === open) : undefined
  const silent = requests.data?.silent ?? 0
  const download = () => {
    const fitting = (all ?? []).filter(matcher(q)).reverse()
    saveFile(`${service.name}-requests.jsonl`, fitting.map((r) => JSON.stringify({ ...r, key: undefined })).join('\n'), 'application/x-ndjson')
  }

  return (
    <div className="relative flex h-full flex-col">
      <Toolbar lead={lead} search={<LineSearch value={q} onSearch={onSearch} />}>
        <More>
          <MenuItem icon={<Download />} disabled={lines.length === 0} onSelect={download}>
            Download
          </MenuItem>
          <MenuSeparator />
          <MenuCheckItem checked={look.wrap} onChange={(wrap) => setLook({ wrap })}>
            Wrap Lines
          </MenuCheckItem>
        </More>
      </Toolbar>
      <div className="mt-5 flex min-h-0 flex-1">
        {failure ? (
          <Failed error={failure} onRetry={() => requests.refetch()} />
        ) : requests.isPending ? (
          <LineShapes stacked />
        ) : lines.length === 0 && !requests.data?.more ? (
          <EmptyState className="flex-1 pb-48" title={q ? 'Nothing matches' : 'No requests yet'} action={q && <Button onClick={() => onSearch('')}>Clear Search</Button>} />
        ) : (
          <Lines
            label={`Requests to ${service.name}`}
            lines={lines}
            columns={COLUMNS}
            wrap={look.wrap}
            brief
            words={words}
            selected={open}
            onSelect={onOpen}
            onOlder={requests.data?.more ? () => setLimit(KEPT) : undefined}
            note={requests.isError ? 'Reconnecting' : silent ? `${pluralize(silent, 'server')} did not answer` : undefined}
          />
        )}
        {current && (
          <RequestDetail
            key={current.key}
            projectId={projectId}
            envId={envId}
            serviceId={service.id}
            request={current}
            onFilter={(filter) => onSearch(narrowed(q, filter))}
            onLine={onLine}
            onClose={() => onOpen(null)}
          />
        )}
        {open && all && !current && (
          <Detail label="Request" title="Request" onClose={() => onOpen(null)}>
            <EmptyState title="This request is no longer kept" />
          </Detail>
        )}
      </div>
    </div>
  )
}

/** One request: what was asked, how it went, and what the service wrote meanwhile. */
function RequestDetail({
  projectId,
  envId,
  serviceId,
  request: r,
  onFilter,
  onLine,
  onClose,
}: {
  projectId: string
  envId: string
  serviceId: string
  request: Request
  onFilter: (filter: string) => void
  onLine: (id: number) => void
  onClose: () => void
}) {
  // It is logged when it is answered, so what the service wrote about it came before.
  const [began, ended] = [Date.parse(r.ts) - r.durationMs - 1000, Date.parse(r.ts) + 1000]
  const output = useQuery({
    queryKey: keys.logsAround(serviceId, envId, r.ts),
    queryFn: () => api.logs(projectId, envId, { from: new Date(began).toISOString(), until: new Date(ended).toISOString(), limit: 50, services: [serviceId] }),
    staleTime: 10_000,
    meta: { silent: true },
  })
  const { copied, copy } = useCopy(`${r.method} https://${r.host}${r.path}`)
  const lines = firstLines((output.data?.entries ?? []).map(lineOf)).slice(-12)
  return (
    <Detail
      label="Request"
      title={exactTime(r.ts)}
      onClose={onClose}
      actions={
        <IconButton label={copied ? 'Copied' : 'Copy'} onClick={copy}>
          {copied ? <Check className="size-4 text-success" /> : <Copy className="size-4" />}
        </IconButton>
      }
    >
      <Message>
        {r.method} {r.path}
      </Message>
      <Facts>
        {facts(r).map((f) => (
          <FactRow key={f.name} name={f.name} value={f.value} filter={f.like} onFilter={onFilter} />
        ))}
      </Facts>
      {lines.length > 0 && <Around title="Output" lines={lines} onOpen={(key) => onLine(Number(key))} />}
    </Detail>
  )
}
