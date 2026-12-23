import { useQuery } from '@tanstack/react-query'
import { useNavigate } from '@tanstack/react-router'
import { Check, Copy, Ellipsis, Rocket } from 'lucide-react'
import { useMemo } from 'react'
import { Code } from '@/components/code/Code'
import { ErrorState } from '@/components/ui/EmptyState'
import { IconButton } from '@/components/ui/IconButton'
import { MenuContent, MenuItem, MenuRoot, MenuTrigger } from '@/components/ui/Menu'
import { Skeleton } from '@/components/ui/Skeleton'
import { api, errorMessage, isApiError } from '@/lib/api'
import { copyText, useCopy } from '@/lib/clipboard'
import { sourceOf } from '@/lib/deploymentSource'
import { stripAnsi } from '@/lib/logStreams'
import { keys } from '@/lib/queries'
import type { LogRecord } from '@/lib/types'
import { Around, Detail, FactRow, Facts, Message } from './Detail'
import { asJSON } from './exportLines'
import { exactTime, factsOf, firstLines, lineOf, messageOf, replicaName } from './line'
import { filterFor } from './query'

const LEVEL = { error: 'Error', warn: 'Warning', info: 'Info', debug: 'Debug' }
/** How many of its service's messages are shown before and after it, and the lines read to find them. */
const NEAR = 5
const READ = 50

/** One message: what it says, its fields, where it was written, and what came around it. */
export function LineDetail({
  projectId,
  envId,
  id,
  message: listed,
  service,
  replicas,
  link,
  around,
  onOpen,
  onFilter,
  onAll,
  onClose,
}: {
  projectId: string
  envId: string
  id: number
  /** The message this line is part of, as far as the list has it. */
  message: LogRecord[]
  /** The one service whose lines the list shows. */
  service?: string
  /** Something here runs more than once. */
  replicas: boolean
  link: string
  /** Shows the lines around it: the list beside does not. */
  around: boolean
  onOpen: (id: number) => void
  onFilter: (filter: string) => void
  /** Shows every line of that time in the list. */
  onAll?: () => void
  onClose: () => void
}) {
  const context = useQuery({
    queryKey: keys.logContext(projectId, envId, id),
    queryFn: () => api.logContext(projectId, envId, id, READ),
    enabled: around || !listed.length,
    // Of the newest line more is still to come.
    refetchInterval: (q) => {
      const lines = q.state.data?.entries
      return lines && lines.length - lines.findIndex((l) => l.id === id) <= NEAR ? 4000 : false
    },
    retry: (n, e) => n < 2 && !(isApiError(e) && e.status === 404),
  })
  const near = useMemo(() => context.data?.entries ?? [], [context.data])
  // Among all the lines of its service it is whole; the list may show only those that were searched for.
  const alone = useMemo(() => messageOf(near, id), [near, id])
  const message = alone.length > listed.length ? alone : listed
  const r = message[0]

  if (!r || (service && r.serviceId !== service)) {
    const gone = !!r || !!context.data || (isApiError(context.error) && context.error.status === 404)
    return (
      <Detail label="Line" title={gone ? 'No longer kept' : ''} onClose={onClose}>
        {!gone && (context.isError ? <ErrorState message={errorMessage(context.error)} onRetry={() => void context.refetch()} /> : <Waiting />)}
      </Detail>
    )
  }

  const line = lineOf(r)
  const text = message.map((l) => stripAnsi(l.message)).join('\n').trimEnd()
  const facts = factsOf(r)
  const firsts = firstLines(near.map(lineOf))
  const here = firsts.findIndex((l) => l.key === line.key)
  return (
    <Detail label="Line" title={exactTime(r.ts)} actions={<Actions text={text} record={r} link={link} projectId={projectId} envId={envId} />} onClose={onClose}>
      {(line.text || message.length > 1) && <Message><Code lang="output">{text.replace(/^ (?=\S)/, '')}</Code></Message>}
      {facts.length > 0 && (
        <Facts>
          {facts.map((f) => (
            <FactRow key={f.name} mono name={f.name} value={f.value} filter={f.asked ? filterFor(f.name, f.value) : undefined} onFilter={onFilter} />
          ))}
        </Facts>
      )}
      <Facts>
        {!service && <FactRow name="Service" value={r.service} filter={filterFor('service', r.service)} onFilter={onFilter} />}
        <FactRow name="Level" value={LEVEL[r.level]} filter={`@level:${r.level}`} onFilter={onFilter} />
        {r.deploymentId && <DeploymentRow projectId={projectId} envId={envId} serviceId={r.serviceId} id={r.deploymentId} onFilter={onFilter} />}
        {replicas && r.replica && <FactRow name="Replica" value={replicaName(r.replica)} filter={filterFor('replica', r.replica)} onFilter={onFilter} />}
        {r.stream !== 'stdout' && <FactRow name="Stream" value={r.stream} filter={`@stream:${r.stream}`} onFilter={onFilter} />}
      </Facts>
      {around && firsts.length > 1 && here >= 0 && (
        <Around
          title="Before and After"
          lines={firsts.slice(Math.max(0, here - NEAR), here + NEAR + 1)}
          current={line.key}
          onOpen={(key) => onOpen(Number(key))}
          action={
            onAll && (
              <button type="button" onClick={onAll} className="text-caption font-medium text-fg-muted transition-colors hover:text-fg">
                Show All
              </button>
            )
          }
        />
      )}
    </Detail>
  )
}

function Actions({ text, record, link, projectId, envId }: { text: string; record: LogRecord; link: string; projectId: string; envId: string }) {
  const { copied, copy } = useCopy(text)
  return (
    <>
      <IconButton label={copied ? 'Copied' : 'Copy'} onClick={copy}>
        {copied ? <Check className="size-4 text-success" /> : <Copy className="size-4" />}
      </IconButton>
      <MenuRoot>
        <MenuTrigger asChild>
          <IconButton label="More" tooltip={false}>
            <Ellipsis className="size-[18px]" />
          </IconButton>
        </MenuTrigger>
        <MenuContent>
          <MenuItem icon={<Copy />} onSelect={() => void copyText(link, 'Link')}>Copy Link</MenuItem>
          <MenuItem icon={<Copy />} onSelect={() => void copyText(JSON.stringify({ ...asJSON(record, { project: projectId, environment: envId }), message: text }, null, 2), 'Line')}>Copy as JSON</MenuItem>
        </MenuContent>
      </MenuRoot>
    </>
  )
}

/** The deployment that wrote it, by what it brought. */
function DeploymentRow({ projectId, envId, serviceId, id, onFilter }: { projectId: string; envId: string; serviceId: string; id: string; onFilter: (filter: string) => void }) {
  const navigate = useNavigate()
  const list = useQuery({ queryKey: keys.deployments(serviceId, envId), queryFn: () => api.deployments(serviceId, envId), staleTime: 60_000 })
  const d = list.data?.find((x) => x.id === id)
  return (
    <FactRow
      name="Deployment"
      value={d ? sourceOf(d).title : list.isPending ? ' ' : id.slice(0, 8)}
      filter={`@deployment:${id}`}
      onFilter={onFilter}
      more={
        d && (
          <MenuItem icon={<Rocket />} onSelect={() => void navigate({ to: '/projects/$projectId', params: { projectId }, search: { env: envId, service: serviceId, tab: 'deployments', deployment: id } })}>
            Open Deployment
          </MenuItem>
        )
      }
    />
  )
}

function Waiting() {
  return (
    <div role="status" aria-label="Loading" className="flex flex-col gap-3 pt-1 animate-appear">
      <Skeleton className="h-3 w-full" />
      <Skeleton className="h-3 w-4/5" />
      <Skeleton className="mt-4 h-3 w-1/2" />
      <Skeleton className="h-3 w-2/5" />
      <Skeleton className="h-3 w-1/2" />
    </div>
  )
}
