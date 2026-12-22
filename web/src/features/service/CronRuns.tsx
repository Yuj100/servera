import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useNavigate } from '@tanstack/react-router'
import { useEffect, useLayoutEffect, useRef, useState } from 'react'
import { Dot, EmptyRow, Group, Row, ShowMore } from '@/components/Pane'
import { Button } from '@/components/ui/Button'
import { CopyButton } from '@/components/ui/CopyButton'
import { SkeletonRows } from '@/components/ui/Skeleton'
import { api, errorMessage } from '@/lib/api'
import { cn } from '@/lib/cn'
import { absoluteTime, relativeTime, stopwatch } from '@/lib/format'
import { stripAnsi } from '@/lib/logStreams'
import { keys, meQuery } from '@/lib/queries'
import { serves } from '@/lib/status'
import type { CronRun } from '@/lib/types'
import { useFailure } from '@/lib/useFailure'
import { useNow } from '@/lib/useNow'
import { useCanDeploy } from '@/lib/workspace'
import { Joints } from '../database/Joints'
import { fellApart, nextLook, printed, runWords } from './runs'
import type { ServiceContext } from './ServicePage'

/** How many the page shows by itself. */
const FIRST = 5

/**
 * A cron job's runs (ADR 0055): when the next one is due, and how the last ones went. A run folds out
 * what it printed, and goes on printing there while it runs.
 */
export function CronRuns({ ctx }: { ctx: ServiceContext }) {
  const { service, state } = ctx.node
  const envId = ctx.environment.id
  const me = useQuery(meQuery).data?.user.id
  const newest = useQuery({
    queryKey: keys.cronRuns(service.id, envId),
    // One more than it shows, to know that there are more.
    queryFn: () => api.cronRuns(service.id, envId, FIRST + 1),
    refetchInterval: (q) => nextLook(q.state.data),
  })
  const [all, setAll] = useState(false)
  const older = useQuery({ queryKey: keys.olderCronRuns(service.id, envId), queryFn: () => api.cronRuns(service.id, envId), enabled: all })
  const failure = useFailure(newest)
  const data = newest.data
  const now = useNow(data?.runs.some((r) => r.status === 'running') ? 1000 : 10_000)
  // Once for each look at the newest, and not again after a failure.
  const stale = !older.isFetching && !older.isError && older.dataUpdatedAt < newest.dataUpdatedAt
  const apart = stale && !!data && !!older.data && fellApart(data.runs, older.data.runs)
  const { refetch } = older
  useEffect(() => {
    if (apart) void refetch()
  }, [apart, refetch])
  // What came while the page was open rises into its place; what was there when it opened does not.
  const [there, setThere] = useState<Set<string> | null>(null)
  if (!there && data) setThere(new Set(data.runs.map((r) => r.id)))

  if (failure) {
    return (
      <Group>
        <EmptyRow
          action={
            <Button size="sm" onClick={() => void newest.refetch()}>
              Try Again
            </Button>
          }
        >
          {errorMessage(failure)}
        </EmptyRow>
      </Group>
    )
  }
  if (!data) return <SkeletonRows rows={3} />

  const known = new Set(data.runs.map((r) => r.id))
  const runs = older.data ? [...data.runs, ...older.data.runs.filter((r) => !known.has(r.id))] : data.runs.slice(0, FIRST)
  // The schedule goes on without the service, but nothing runs then.
  const next = serves(state) ? data.nextRunAt : undefined
  if (runs.length === 0 && !next) return null
  return (
    <Group>
      {next && (
        <Row
          className={plain}
          lead={<span className="size-2" />}
          title={runs.length ? 'Next run' : 'First run'}
          value={
            <time dateTime={next} title={absoluteTime(next)}>
              {Date.parse(next) > now + 30_000 ? relativeTime(next, now) : 'any moment'}
            </time>
          }
        />
      )}
      {runs.map((r) => {
        const fresh = !!there && !there.has(r.id) && Date.parse(r.startedAt) > now - 60_000
        return <RunRow key={r.id} ctx={ctx} run={r} now={now} fresh={fresh} mine={r.trigger === 'manual' && r.triggeredBy === me} />
      })}
      {data.runs.length > FIRST && !older.data && (
        <ShowMore older onPress={() => setAll(true)} busy={older.isFetching} />
      )}
    </Group>
  )
}

/** A row that does not fold out keeps the place of the chevron, so the times stand in one line. */
const plain = 'pr-12!'

/** `mine`: this person started it, so one that begins while they look is open. */
function RunRow({ ctx, run: r, now, fresh, mine }: { ctx: ServiceContext; run: CronRun; now: number; fresh: boolean; mine: boolean }) {
  // One that never started has nothing to show.
  const folds = r.status !== 'skipped'
  const [open, setOpen] = useState(folds && fresh && mine)
  const { title, note } = runWords(r)
  const running = r.status === 'running'
  const failed = r.status === 'failed'
  return (
    <div className={cn(fresh && 'animate-expand')}>
      <Row
        lead={running ? <Dot tone="warning" className="animate-pulse-dot" /> : failed ? <Dot tone="danger" /> : <span className="size-2" />}
        title={title}
        note={note && <Joints text={note} at={/(?<=[._/:-])/} />}
        tone={failed ? 'danger' : undefined}
        value={
          running ? (
            <span className="text-warning">{stopwatch(now - Date.parse(r.startedAt))}</span>
          ) : (
            <time dateTime={r.startedAt} title={absoluteTime(r.startedAt)}>
              {relativeTime(r.startedAt, now)}
            </time>
          )
        }
        {...(folds ? { open, onPress: () => setOpen((o) => !o) } : { className: plain })}
      />
      {open && <Printed ctx={ctx} run={r} mine={mine} />}
    </div>
  )
}

function Printed({ ctx, run: r, mine }: { ctx: ServiceContext; run: CronRun; mine: boolean }) {
  const navigate = useNavigate()
  const qc = useQueryClient()
  const mayStop = useCanDeploy(ctx.projectId) && r.status === 'running'
  const stop = useMutation({
    mutationFn: () => api.stopCron(r.serviceId, r.environmentId),
    onSettled: () => qc.invalidateQueries({ queryKey: keys.cronRuns(r.serviceId, r.environmentId) }),
  })
  const box = useRef<HTMLPreElement>(null)
  const [follow, setFollow] = useState(true)
  const { text, cut } = printed(stripAnsi(r.output))
  useLayoutEffect(() => {
    if (follow && box.current) box.current.scrollTop = box.current.scrollHeight
  }, [text, follow])
  const facts = [r.trigger === 'manual' && `Run by ${mine ? 'you' : r.triggeredByName || 'hand'}`, r.exitCode ? `Exit code ${r.exitCode}` : '', absoluteTime(r.startedAt)].filter(Boolean).join(' · ')
  return (
    <div className="animate-fade-in pr-3 pb-4 pl-11 max-sm:pl-5">
      <div className="flex min-h-8 items-center gap-1 text-caption text-fg-muted">
        <span className="min-w-0 flex-1">{facts}</span>
        {cut && r.deploymentId && (
          <Button variant="ghost" size="xs" onClick={() => void navigate({ to: '.', search: (prev: Record<string, unknown>) => ({ ...prev, deployment: r.deploymentId }) })}>
            Show All
          </Button>
        )}
        {mayStop && (
          <Button size="xs" loading={stop.isPending} onClick={() => stop.mutate()}>
            Stop
          </Button>
        )}
        {text && <CopyButton value={text} label="Copy Output" />}
      </div>
      {text ? (
        <pre
          ref={box}
          tabIndex={0}
          aria-label="Output"
          onScroll={(e) => {
            const el = e.currentTarget
            setFollow(el.scrollHeight - el.scrollTop - el.clientHeight < 24)
          }}
          className="mt-1 max-h-80 overflow-y-auto overscroll-contain pr-2 font-mono text-caption leading-5 break-words whitespace-pre-wrap focus-visible:-outline-offset-2"
        >
          {text}
        </pre>
      ) : (
        <p className="mt-1 text-body text-fg-muted">{r.status === 'running' ? 'Nothing printed yet' : 'It printed nothing'}</p>
      )}
    </div>
  )
}
