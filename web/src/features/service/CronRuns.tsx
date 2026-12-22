import { useQuery } from '@tanstack/react-query'
import { ChevronRight } from 'lucide-react'
import { useState } from 'react'
import { api } from '@/lib/api'
import { cn } from '@/lib/cn'
import { absoluteTime, duration, relativeTime } from '@/lib/format'
import { keys } from '@/lib/queries'
import type { CronRun } from '@/lib/types'
import type { ServiceContext } from './ServicePage'

const tone: Record<string, string> = {
  succeeded: 'bg-success',
  failed: 'bg-danger',
  running: 'bg-warning animate-pulse-dot',
  skipped: 'bg-fg-subtle',
}

/**
 * A cron service's runs (ADR 0055): how each started and ended, newest first, with when the next is
 * due. A run folds out the end of its output.
 */
export function CronRuns({ ctx }: { ctx: ServiceContext }) {
  const { service } = ctx.node
  const envId = ctx.environment.id
  const q = useQuery({
    queryKey: keys.cronRuns(service.id, envId),
    queryFn: () => api.cronRuns(service.id, envId),
    // Close while one runs; otherwise a scheduled run shows up within half a minute.
    refetchInterval: (query) => (query.state.data?.runs.some((r) => r.status === 'running') ? 3000 : 30_000),
  })
  const runs = q.data?.runs ?? []
  const next = q.data?.nextRunAt
  const [shown, setShown] = useState(10)
  if (q.isPending) return null
  return (
    <section>
      <div className="mb-3 flex items-center justify-between gap-3">
        <h3 className="text-body font-semibold text-fg-muted">Runs</h3>
        {next && (
          <span className="text-caption text-fg-muted" title={absoluteTime(next)}>
            Next {relativeTime(next).replace(/ ago$/, '')}
          </span>
        )}
      </div>
      {runs.length === 0 ? (
        <p className="text-body text-fg-muted">No runs yet.</p>
      ) : (
        <ul className="-mx-2.5">
          {runs.slice(0, shown).map((r) => (
            <RunRow key={r.id} run={r} />
          ))}
        </ul>
      )}
      {runs.length > shown && (
        <button type="button" onClick={() => setShown((n) => n + 20)} className="mt-2 text-body text-fg-muted hover:text-fg">
          Show older
        </button>
      )}
    </section>
  )
}

function RunRow({ run: r }: { run: CronRun }) {
  const [open, setOpen] = useState(false)
  const took = r.finishedAt && r.status !== 'skipped' ? duration(new Date(r.finishedAt).getTime() - new Date(r.startedAt).getTime()) : ''
  const by = r.trigger === 'manual' ? `Run by ${r.triggeredByName || 'hand'}` : 'Scheduled'
  const outcome =
    r.status === 'running'
      ? 'running'
      : r.status === 'skipped'
        ? 'skipped: the previous run was still running'
        : r.status === 'succeeded'
          ? 'exit 0'
          : r.detail || 'failed'
  const hasOutput = !!r.output
  const line = (
    <>
      <span className={cn('size-2 shrink-0 rounded-full', tone[r.status] ?? 'bg-fg-subtle')} aria-label={r.status} role="img" />
      <span className="w-32 shrink-0 truncate text-body">{by}</span>
      <span className={cn('min-w-0 flex-1 truncate text-body', r.status === 'failed' ? 'text-danger' : 'text-fg-muted')}>{outcome}</span>
      {took && <span className="shrink-0 text-caption text-fg-muted tabular-nums">{took}</span>}
      <time dateTime={r.startedAt} title={absoluteTime(r.startedAt)} className="w-24 shrink-0 text-right text-caption text-fg-muted">
        {relativeTime(r.startedAt)}
      </time>
      <ChevronRight className={cn('size-3.5 shrink-0 text-fg-subtle transition-transform', open && 'rotate-90', !hasOutput && 'invisible')} aria-hidden />
    </>
  )
  return (
    <li>
      {hasOutput ? (
        <button
          type="button"
          aria-expanded={open}
          onClick={() => setOpen((o) => !o)}
          className="flex w-full items-center gap-3 rounded-control px-2.5 py-2 text-left transition-colors hover:bg-surface-2"
        >
          {line}
        </button>
      ) : (
        <div className="flex items-center gap-3 px-2.5 py-2">{line}</div>
      )}
      {open && (
        <pre className="mx-2.5 mb-2 max-h-72 overflow-auto rounded-control bg-surface-2 p-3 font-mono text-micro leading-relaxed whitespace-pre-wrap text-fg-muted">
          {r.output}
        </pre>
      )}
    </li>
  )
}
