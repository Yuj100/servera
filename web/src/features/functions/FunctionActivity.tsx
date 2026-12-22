import { useQuery } from '@tanstack/react-query'
import { useNavigate } from '@tanstack/react-router'
import { useState } from 'react'
import { ActionRow, Dot, EmptyRow, Group, Row } from '@/components/Pane'
import { Button } from '@/components/ui/Button'
import { SkeletonRows } from '@/components/ui/Skeleton'
import { api, errorMessage } from '@/lib/api'
import { cn } from '@/lib/cn'
import { absoluteTime, capital, latency, relativeTime } from '@/lib/format'
import { useFunctionActivity } from '@/lib/functionActivity'
import { keep } from '@/lib/kept'
import { stripAnsi } from '@/lib/logStreams'
import { keys } from '@/lib/queries'
import type { FunctionCall } from '@/lib/types'
import { useFailure } from '@/lib/useFailure'
import { useNow } from '@/lib/useNow'
import { useCanDeploy } from '@/lib/workspace'
import { Joints } from '../database/Joints'
import { ownWords } from '../service/runs'
import type { ServiceContext } from '../service/ServicePage'
import { asked, inPlace, type Asked } from './requests'

/** How many the page shows by itself; one that failed is always there. */
const FIRST = 5

/** What a serverless function was asked lately, and how it went (ADR 0067). Pressing one folds out what it printed meanwhile. */
export function FunctionRequests({ ctx }: { ctx: ServiceContext }) {
  const { service, config } = ctx.node
  const envId = ctx.environment.id
  const answer = useFunctionActivity(service.id, envId, true)
  const failure = useFailure(answer)
  const activity = answer.data
  const canTest = useCanDeploy(ctx.projectId) && config.source.mode !== 'worker'
  const navigate = useNavigate()
  const [all, setAll] = useState(false)
  const [order, setOrder] = useState<string[]>([])
  const now = useNow(10_000)
  const open = (tab: 'code' | 'logs') => void navigate({ to: '.', search: (prev: Record<string, unknown>) => ({ ...prev, tab }) })

  if (failure) {
    return (
      <Group>
        <EmptyRow
          action={
            <Button size="sm" onClick={() => void answer.refetch()}>
              Try Again
            </Button>
          }
        >
          {errorMessage(failure)}
        </EmptyRow>
      </Group>
    )
  }
  if (!activity) return <SkeletonRows rows={3} />
  if (!activity.serverless) return null
  const { rows, order: next } = inPlace(asked(activity.recent ?? []), order)
  if (next !== order) setOrder(next)
  const shown = all ? rows : rows.filter((r, i) => i < FIRST || r.failed)
  const why = activity.lastError
  return (
    <Group>
      {why && <Row lead={<Dot tone="danger" />} title="Its last start failed" note={ownWords(why) ?? capital(why)} tone="danger" onPress={() => open('logs')} />}
      {shown.map((r) => (
        <RequestRow key={r.key} ctx={ctx} request={r} now={now} />
      ))}
      {rows.length > shown.length && (
        <ActionRow icon={<span className="size-2" />} onPress={() => setAll(true)}>
          {`Show ${rows.length - shown.length} More`}
        </ActionRow>
      )}
      {rows.length === 0 && (
        <EmptyRow
          action={
            canTest && (
              <Button
                size="sm"
                onClick={() => {
                  keep(`code.test:${service.id}:${envId}`, true)
                  open('code')
                }}
              >
                Test
              </Button>
            )
          }
        >
          No recent requests
        </EmptyRow>
      )}
    </Group>
  )
}

function RequestRow({ ctx, request: r, now }: { ctx: ServiceContext; request: Asked; now: number }) {
  // What is folded out is the one that was pressed, also when the next has been answered.
  const [open, setOpen] = useState<FunctionCall | null>(null)
  const at = new Date(r.at).toISOString()
  return (
    <div>
      <Row
        lead={r.failed ? <Dot tone="danger" /> : <span className="size-2" />}
        title={
          <span className={cn('block', open ? 'wrap-anywhere whitespace-normal' : 'truncate')}>
            <span className="font-normal text-fg-muted">{r.method}</span> {open ? <Joints text={open.path} at={/(?<=[._/&?=-])/} /> : r.place}
          </span>
        }
        note={r.note}
        tone={r.failed ? 'danger' : undefined}
        value={
          <span className="flex">
            {!r.failed && (
              <span className={cn(r.status < 400 && 'max-sm:hidden')}>
                {r.cold && 'cold start, '}
                {r.status < 400 ? latency(r.durationMs) : r.status}
              </span>
            )}
            <time dateTime={at} title={absoluteTime(at)} className="min-w-22 text-right">
              {relativeTime(at, now)}
            </time>
          </span>
        }
        open={!!open}
        onPress={() => setOpen(open ? null : r)}
      />
      {open && <Printed ctx={ctx} request={open} />}
    </div>
  )
}

/** What the function printed between a request and its answer. */
function Printed({ ctx, request: r }: { ctx: ServiceContext; request: FunctionCall }) {
  const service = ctx.node.service.id
  const envId = ctx.environment.id
  const log = useQuery({
    queryKey: keys.functionCall(service, envId, r.at),
    queryFn: () => api.logs(ctx.projectId, envId, { from: new Date(r.at - r.durationMs - 20).toISOString(), until: new Date(r.at + 500).toISOString(), services: [service], limit: 200 }),
    // A line reaches the store a moment after it was printed.
    refetchInterval: () => (Date.now() - r.at < 10_000 ? 1000 : false),
  })
  const lines = log.data?.entries.filter((l) => l.replica.endsWith(`-${r.instance}`))
  const at = new Date(r.at).toISOString()
  return (
    <div className="animate-fade-in pt-1.5 pr-5 pb-5 pl-11 max-sm:pl-5">
      <p className="text-caption text-fg-muted">
        {[r.status >= 400 ? latency(r.durationMs) : r.status ? `${r.status} in ${latency(r.durationMs)}` : '', r.cold && 'cold start', absoluteTime(at)].filter(Boolean).join(' · ')}
      </p>
      <div className="mt-2 -ml-3 max-h-80 min-h-5 overflow-y-auto overscroll-contain pl-3">
        {lines?.map((l) => (
          <p key={l.id} className="relative font-mono text-caption leading-5 break-words whitespace-pre-wrap [tab-size:4]">
            {l.level === 'error' && <span aria-hidden className="absolute inset-y-0 -left-3 w-[3px] bg-danger" />}
            {stripAnsi(l.message)}
          </p>
        ))}
        {(lines?.length === 0 || log.isError) && <p className="animate-fade-in text-body text-fg-muted">{log.isError ? 'Its log could not be read' : 'It printed nothing'}</p>}
      </div>
    </div>
  )
}
