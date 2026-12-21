import { AttentionList } from './Attention'
import { CronRuns } from './CronRuns'
import { FunctionRequests } from '../functions/FunctionActivity'
import { activitySummary, useFunctionActivity } from '@/lib/functionActivity'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { ArrowRight, ArrowUpRight, ChevronRight, Play, RotateCcw, ScrollText, Server, Settings2 } from 'lucide-react'
import { useNavigate } from '@tanstack/react-router'
import { useId, useState, type ReactNode } from 'react'
import { toast } from 'sonner'
import { Button } from '@/components/ui/Button'
import { CopyButton } from '@/components/ui/CopyButton'
import { InfoTip } from '@/components/ui/InfoTip'
import { api } from '@/lib/api'
import { cn } from '@/lib/cn'
import { deploymentNodeNames, replicasWithNodes } from '@/lib/replicas'
import { describeSchedule } from '@/lib/cron'
import { domainCopy, domainHref, domainState, openHost, orderDomains, primaryDomain } from '@/lib/domainState'
import { absoluteTime, bytes, clockTime, dayTime, megabytes, percent, relativeTime } from '@/lib/format'
import { keys, useDeploy, useDeployments, useNodes, useRedeploy, useTCPProxies } from '@/lib/queries'
import { deploymentReason, deploymentStatusInfo, isInProgress, serviceStatusInfo } from '@/lib/status'
import { triggerName } from '@/lib/triggers'
import { sourceOf } from '@/lib/deploymentSource'
import type { ServicePanelContext } from './ServicePanel'

const RANGES = [
  { id: '1h', label: '1H', metrics: '1h', http: '1h' },
  { id: '6h', label: '6H', metrics: '6h', http: '6h' },
  { id: '24h', label: '24H', metrics: '24h', http: '24h' },
  // Request metrics are kept for 24 hours on the edge; a week shows resources only for its span.
  { id: '7d', label: '7D', metrics: '168h', http: '24h' },
] as const
type Range = (typeof RANGES)[number]

const dotTone: Record<string, string> = {
  success: 'bg-success',
  warning: 'bg-warning',
  danger: 'bg-danger',
  neutral: 'bg-fg-subtle',
  info: 'bg-fg-subtle',
}

function ms(v: number) {
  return v >= 1000 ? `${(v / 1000).toFixed(2)} s` : `${Math.round(v)} ms`
}

/**
 * The first thing a service shows: is it OK, how to reach it and where it runs, how it is doing,
 * and what changed lately. Facts sit in rows of their own, so a new one is a new row and nothing
 * grows into a sentence; a failure leads with what happened and what to do.
 */
export function OverviewTab({
  ctx,
  onShowLogs,
  onShowDeployments,
  onOpenDeployment,
}: {
  ctx: ServicePanelContext
  onShowLogs: () => void
  onShowDeployments: () => void
  onOpenDeployment: (id: string) => void
}) {
  const running = ctx.node.deployment?.status === 'active'
  return (
    <div className="flex flex-col gap-10 px-4 sm:px-7 pt-6 pb-16">
      <StatusHero ctx={ctx} onShowLogs={onShowLogs} />
      {(ctx.node.attention?.length ?? 0) > 0 && (
        <AttentionList projectId={ctx.projectId} serviceId={ctx.node.service.id} items={ctx.node.attention} />
      )}
      <Facts ctx={ctx} />
      {ctx.node.config.deploy.cronSchedule && <CronRuns ctx={ctx} />}
      {ctx.node.config.source.type === 'code' && ctx.node.config.deploy.scale && running && (
        <FunctionRequests serviceId={ctx.node.service.id} environmentId={ctx.environment.id} />
      )}
      <Activity ctx={ctx} running={running} />
      <Replicas ctx={ctx} />
      <RecentDeploys ctx={ctx} onOpen={onOpenDeployment} onShowAll={onShowDeployments} />
    </div>
  )
}

/** A section's heading, with what belongs beside it. */
function Heading({ children, aside }: { children: ReactNode; aside?: ReactNode }) {
  return (
    <div className="mb-3 flex items-center justify-between gap-3">
      <h3 className="text-body font-semibold text-fg-muted">{children}</h3>
      {aside}
    </div>
  )
}

// ---- status -----------------------------------------------------------------------------------

function StatusHero({ ctx, onShowLogs }: { ctx: ServicePanelContext; onShowLogs: () => void }) {
  const { service, deployment: d, domains, config, replicas } = ctx.node
  const qc = useQueryClient()
  const asleep = ctx.node.asleep && !ctx.node.next
  const info = serviceStatusInfo(ctx.node.next ?? d, !!config.deploy.cronSchedule, asleep, ctx.node.idle && !ctx.node.next)
  // A serverless function says whether it runs now, from its gateway (ADR 0067).
  const fn = useFunctionActivity(service.id, ctx.environment.id, config.source.type === 'code' && !!config.deploy.scale).data
  const wake = useMutation({
    mutationFn: () => api.wakeService(service.id, ctx.environment.id),
    onSuccess: () => {
      toast.success(`${service.name} is waking up`)
      void qc.invalidateQueries({ queryKey: keys.canvas(ctx.projectId, ctx.environment.id) })
    },
  })
  const redeploy = useRedeploy(ctx.projectId, ctx.environment.id)
  const deploy = useDeploy(ctx.projectId, ctx.environment.id)
  const failed = d && (d.status === 'failed' || d.status === 'crashed')
  const oom = replicas?.some((r) => r.oomKilled)
  const domain = primaryDomain(domains)

  const schedule = config.deploy.cronSchedule
  const runNow = useMutation({
    mutationFn: () => api.runCron(service.id, ctx.environment.id),
    onSuccess: () => {
      toast.success(`A run of ${service.name} started`)
      // It shows in Runs as it starts, and its end soon after.
      setTimeout(() => void qc.invalidateQueries({ queryKey: keys.cronRuns(service.id, ctx.environment.id) }), 800)
    },
  })
  // One line: what runs and since when. Where it runs, its disk and restarts are rows below.
  let summary = ''
  if (asleep) {
    summary = 'Wakes on its first request'
  } else if (d?.status === 'active') {
    const what = sourceOf(d).title
    summary = schedule ? `${what} · runs ${describeSchedule(schedule)} (UTC)` : `${what} · ${relativeTime(d.liveAt ?? d.startedAt ?? d.updatedAt)}`
  } else if (d && isInProgress(d.status)) {
    summary = `Started ${relativeTime(d.createdAt)}`
  } else if (d?.status === 'removed') {
    summary = `Stopped ${relativeTime(d.finishedAt ?? d.updatedAt)}`
  } else if (!d) {
    summary = config.source.type ? 'Not deployed yet' : 'Connect a repository or an image in Settings'
  }

  const doRedeploy = () =>
    d && redeploy.mutate({ id: d.id, serviceId: service.id }, { onSuccess: () => toast.success(`Redeploying ${service.name}`) })
  // Where the fix is, when the failure says it: the build's settings, or the memory limit.
  const navigate = useNavigate()
  const fixAt: { section: string; label: string } | undefined = oom
    ? { section: 'scale', label: 'Memory Limit' }
    : /dockerfile|build\/start commands|build command|start command/i.test(d?.statusDetail ?? '') && config.source.type === 'repo'
      ? { section: 'build', label: 'Build Settings' }
      : undefined
  const openFix = () =>
    fixAt &&
    void navigate({
      to: '/projects/$projectId',
      params: { projectId: ctx.projectId },
      search: (prev) => ({ ...prev, service: service.id, tab: 'settings', section: fixAt.section }),
    })

  if (failed) {
    return (
      <section className="rounded-panel bg-danger-soft px-6 py-5">
        <div className="flex items-center gap-2.5">
          <span className="size-2.5 rounded-full bg-danger" aria-hidden />
          <h3 className="text-heading leading-none font-bold tracking-tight text-danger">{info.label}</h3>
          <span className="ml-1 text-body text-fg-muted">{relativeTime(d.finishedAt ?? d.updatedAt)}</span>
        </div>
        <p className="mt-3 text-lead leading-relaxed">
          {oom ? 'It ran out of memory. Raise its memory limit or find what holds on to memory.' : d.statusDetail || 'It stopped without a message.'}
        </p>
        <div className="mt-4 flex flex-wrap gap-2">
          <Button variant="primary" size="sm" icon={<RotateCcw className="size-3.5" />} loading={redeploy.isPending} onClick={doRedeploy}>
            Redeploy
          </Button>
          <Button size="sm" icon={<ScrollText className="size-3.5" />} onClick={onShowLogs}>
            View Logs
          </Button>
          {fixAt && (
            <Button size="sm" icon={<Settings2 className="size-3.5" />} onClick={openFix}>
              {fixAt.label}
            </Button>
          )}
        </div>
      </section>
    )
  }

  return (
    <section className="flex items-center gap-4">
      <div className="min-w-0 flex-1">
        <div className="flex items-center gap-2.5">
          <span className={cn('size-2.5 shrink-0 rounded-full', dotTone[info.tone], info.busy && 'animate-pulse-dot')} aria-hidden />
          <h3 className="text-heading leading-tight font-semibold tracking-tight">
            {asleep ? 'Asleep' : d?.status === 'active' ? (schedule ? 'Scheduled' : fn?.serverless ? activitySummary(fn) : 'Online') : info.label}
          </h3>
        </div>
        {summary && <p className="mt-0.5 truncate text-body text-fg-muted">{summary}</p>}
      </div>
      <div className="flex shrink-0 gap-2">
        {!d && config.source.type && (
          <Button variant="primary" size="sm" loading={deploy.isPending} onClick={() => deploy.mutate(service.id)}>
            Deploy Now
          </Button>
        )}
        {asleep && (
          <Button size="sm" variant="primary" loading={wake.isPending} onClick={() => wake.mutate()}>
            Wake Up
          </Button>
        )}
        {schedule && d?.status === 'active' && (
          <Button size="sm" variant="primary" icon={<Play className="size-3.5" />} loading={runNow.isPending} onClick={() => runNow.mutate()}>
            Run Now
          </Button>
        )}
        {d && !isInProgress(d.status) && (
          <Button size="sm" variant="outline" icon={<RotateCcw className="size-3.5" />} loading={redeploy.isPending} onClick={doRedeploy}>
            Redeploy
          </Button>
        )}
        {domain && d?.status === 'active' && (
          <a
            href={domainHref(domain)}
            target="_blank"
            rel="noreferrer noopener"
            className="inline-flex h-7 items-center gap-1.5 rounded-lg bg-surface-2 px-3 text-body font-medium transition-colors hover:bg-surface-3"
          >
            Open
            <ArrowUpRight className="size-3.5 text-fg-muted" />
          </a>
        )}
      </div>
    </section>
  )
}

// ---- facts --------------------------------------------------------------------------------------

/** A fact: a quiet label on the left, its value on the right, on a hairline. */
function Row({ label, children, copy }: { label: string; children: ReactNode; copy?: string }) {
  return (
    <div className="flex min-h-9 items-center gap-4">
      <dt className="w-20 shrink-0 text-body text-fg-muted">{label}</dt>
      <dd className="min-w-0 flex-1 text-body">{children}</dd>
      {copy && <CopyButton value={copy} label={`Copy ${copy}`} />}
    </div>
  )
}

/** How to reach the service and where it runs, one fact a row. */
function Facts({ ctx }: { ctx: ServicePanelContext }) {
  const { service, domains, config, deployment: d, replicas, volumes } = ctx.node
  const proxies = useTCPProxies(service.id, ctx.environment.id)
  const nodes = useNodes(30_000)
  const qc = useQueryClient()
  const failed = d?.status === 'failed' || d?.status === 'crashed'
  // An app with no public address yet: one click gives it a generated domain. A cron job needs none.
  const unexposed = service.kind === 'app' && !failed && domains.length === 0 && (proxies.data?.length ?? 0) === 0 && !config.deploy.cronSchedule
  const generate = useMutation({
    mutationFn: () => api.createDomain(service.id, ctx.environment.id, {}),
    onSuccess: (dm) => {
      toast.success(`${dm.hostname} added`)
      void qc.invalidateQueries({ queryKey: keys.domains(service.id, ctx.environment.id) })
      void qc.invalidateQueries({ queryKey: keys.canvas(ctx.projectId, ctx.environment.id) })
    },
  })
  const [all, setAll] = useState(false)
  const ordered = orderDomains(domains)
  const shown = all ? ordered : ordered.slice(0, 3)
  const port = config.networking.port
  const privateHost = `${service.slug}.servera.internal${port ? `:${port}` : ''}`
  const aliases = [service.slug, ...(config.networking.aliases ?? []).filter((a) => a && a !== service.slug)]
  const where = d?.status === 'active' ? deploymentNodeNames(d, nodes.data) : []
  const restarts = replicas?.reduce((n, r) => n + r.restarts, 0) ?? 0
  const volume = volumes[0]
  const schedule = config.deploy.cronSchedule

  return (
    <dl className="flex flex-col">
      {unexposed && (
        <Row label="Public">
          <span className="flex items-center gap-3">
            <span className="flex-1 text-fg-muted">None</span>
            <Button size="sm" loading={generate.isPending} onClick={() => generate.mutate()}>
              Generate Domain
            </Button>
          </span>
        </Row>
      )}
      {shown.map((dm, i) => {
        const live = dm.dns?.state === 'live' || dm.dns?.state === 'local'
        const href = domainHref(dm)
        return (
          <Row key={dm.id} label={i > 0 ? '' : dm.localHostname ? 'This computer' : 'Public'} copy={domainCopy(dm)}>
            {dm.hostname.startsWith('*.') ? (
              <span className="truncate">{dm.hostname}</span>
            ) : (
              <a href={href} target="_blank" rel="noreferrer noopener" className="truncate hover:underline">
                {openHost(dm)}
              </a>
            )}
            {!live && dm.dns?.state !== 'unchecked' && <span className="ml-2 text-warning">{domainState(dm).label}</span>}
          </Row>
        )
      })}
      {domains.length > 3 && !all && (
        <Row label="">
          <button type="button" onClick={() => setAll(true)} className="text-fg-muted hover:text-fg">
            {domains.length - 3} more
          </button>
        </Row>
      )}
      {(proxies.data ?? []).map((p) => (
        <Row key={p.id} label="TCP" copy={`${p.domain}:${p.publicPort}`}>
          <span className="inline-flex items-center gap-1.5 font-mono text-caption">
            <span className="truncate">
              {p.domain}:{p.publicPort}
            </span>
            <ArrowRight className="size-3 shrink-0 text-fg-subtle" aria-label="to" />
            <span className="text-fg-muted">:{p.applicationPort}</span>
          </span>
        </Row>
      ))}
      <Row label="Private" copy={privateHost}>
        <span className="font-mono text-caption">{privateHost}</span>
        <span className="ml-2 text-fg-subtle">also {aliases.join(', ')}</span>
      </Row>
      {schedule && <Row label="Schedule">{`${describeSchedule(schedule)} (UTC)`}</Row>}
      {where.length > 0 && (
        <Row label="Runs on">
          {where.join(', ')}
          {replicas && replicas.length > 1 && <span className="text-fg-muted"> · {replicas.length} replicas</span>}
          {restarts > 0 && <span className="text-warning"> · restarted {restarts === 1 ? 'once' : `${restarts} times`}</span>}
        </Row>
      )}
      {volume?.usedBytes ? <Row label="Disk">{bytes(volume.usedBytes)}</Row> : null}
    </dl>
  )
}

// ---- activity ---------------------------------------------------------------------------------

/** How it is doing, as numbers with a trend beside them; the Metrics view has the charts. */
function Activity({ ctx, running }: { ctx: ServicePanelContext; running: boolean }) {
  const [range, setRange] = useState<Range>(RANGES[2])
  const { service, config, domains } = ctx.node
  const envId = ctx.environment.id
  const hasHTTP = service.kind !== 'database' && domains.length > 0
  const metrics = useQuery({
    queryKey: keys.serviceMetrics(service.id, envId, range.metrics),
    queryFn: () => api.serviceMetrics(service.id, envId, range.metrics),
    refetchInterval: 60_000,
  })
  const http = useQuery({
    queryKey: keys.httpMetrics(service.id, envId, range.http),
    queryFn: () => api.httpMetrics(service.id, envId, range.http),
    refetchInterval: 30_000,
    enabled: hasHTTP,
  })
  const pts = metrics.data?.points ?? []
  const times = pts.map((p) => p.ts)
  const limitMB = config.deploy.resources.memoryMB
  const cpus = config.deploy.resources.cpus
  const h = http.data
  const hp = h?.points ?? []
  const quiet = !running && metrics.isSuccess && pts.length === 0 && !h?.summary.requests

  return (
    <section>
      <Heading
        aside={
          <div className="inline-flex h-7 items-center rounded-control bg-surface-2 p-0.5" role="radiogroup" aria-label="Time range">
            {RANGES.map((r) => (
              <button
                key={r.id}
                type="button"
                role="radio"
                aria-checked={range.id === r.id}
                onClick={() => setRange(r)}
                className={cn(
                  'h-6 rounded-xs px-2.5 text-micro font-semibold tabular-nums transition-colors',
                  range.id === r.id ? 'bg-surface-3 text-fg' : 'text-fg-muted hover:text-fg',
                )}
              >
                {r.label}
              </button>
            ))}
          </div>
        }
      >
        Activity
      </Heading>
      {quiet ? (
        <p className="py-3 text-body text-fg-muted">No activity in this range</p>
      ) : (
        <div className="@container">
          <div className="grid grid-cols-1 gap-x-10 gap-y-4 @lg:grid-cols-2">
            <Trend
              label="CPU"
              value={running ? percent(ctx.node.cpuPercent) : '—'}
              note={cpus ? `of ${cpus} vCPU` : undefined}
              limit={cpus ? cpus * 100 : undefined}
              times={times}
              values={pts.map((p) => p.cpuPercent)}
              format={(v) => (v === 0 ? '0%' : v < 1 ? `${+v.toPrecision(2)}%` : v < 10 ? `${+v.toFixed(1)}%` : `${Math.round(v)}%`)}
              tone="text-[var(--series-1)]"
            />
            <Trend
              label="Memory"
              value={running ? megabytes(ctx.node.memoryMB) : '—'}
              note={limitMB ? `of ${megabytes(limitMB)}` : undefined}
              limit={limitMB || undefined}
              times={times}
              values={pts.map((p) => p.memoryBytes / 2 ** 20)}
              format={(v) => megabytes(v)}
              tone="text-[var(--series-2)]"
            />
            {hasHTTP && (
              <>
                <Trend
                  label="Requests"
                  about="Requests answered over the range, and the share that failed with a server error (5xx)."
                  value={(h?.summary.requests ?? 0).toLocaleString()}
                  note={h?.summary.requests ? `${(h.summary.errorRate * 100).toFixed(1)}% errors` : undefined}
                  times={hp.map((p) => p.ts)}
                  values={hp.map((p) => p.requests)}
                  format={(v) => Math.round(v).toLocaleString()}
                  tone="text-[var(--series-3)]"
                />
                <Trend
                  label="Response time"
                  about="95 of every 100 requests were answered in this time or less (the 95th percentile): a slow few do not hide behind a fast average."
                  value={h?.summary.requests ? ms(h.summary.p95Ms) : '—'}
                  times={hp.map((p) => p.ts)}
                  values={hp.map((p) => (p.requests ? p.p95Ms : 0))}
                  format={ms}
                  tone="text-[var(--series-7)]"
                />
              </>
            )}
          </div>
        </div>
      )}
    </section>
  )
}

/**
 * A metric's value and its trend over the range, drawn small: no axes, the shape is the point.
 * Hovering shows the value and time under the pointer; the peak is named under the label.
 */
function Trend({
  label,
  about,
  value,
  note,
  times,
  values,
  limit,
  format,
  tone,
}: {
  label: string
  /** What the number means, in plain words, behind an info tip. */
  about?: ReactNode
  /** The service's limit in the values' unit: drawn as a dashed line, and the scale reaches it. */
  limit?: number
  value: string
  note?: string
  times: string[]
  values: number[]
  format: (v: number) => string
  tone: string
}) {
  const [at, setAt] = useState<number | null>(null)
  const fill = useId()
  const W = 300
  const H = 32
  const peak = Math.max(...values, 0)
  const peakAt = values.indexOf(peak)
  // A trend needs two points: with fewer (nothing measured in the range yet) the line still runs
  // across, flat at the one value or at zero, so the row never stands empty.
  const series = values.length > 1 ? values : [values[0] ?? 0, values[0] ?? 0]
  const measured = values.length > 1
  // With a limit the question is how close the peak came to it, so the scale runs to the limit.
  // One value alone sits halfway up, not pinned to the top.
  const top = Math.max(limit ?? 0, measured ? peak : peak * 2) || 1
  const step = W / (series.length - 1)
  const y = (v: number) => H - 3 - (v / top) * (H - 6)
  const line = series.map((v, i) => `${i ? 'L' : 'M'}${(i * step).toFixed(1)},${y(v).toFixed(1)}`).join(' ')
  const area = `${line} L${((series.length - 1) * step).toFixed(1)},${H} L0,${H} Z`
  const hover = measured && at !== null && values[at] !== undefined
  // The day too when the range spans more than one.
  const long = times.length > 1 && new Date(times[times.length - 1]).getTime() - new Date(times[0]).getTime() > 86_400_000
  const clock = (iso: string) => (long ? dayTime(iso) : clockTime(iso, { seconds: false }))
  return (
    <div className="flex items-center gap-3">
      <div className="w-32 shrink-0">
        <p className="flex items-center gap-1 text-body text-fg-muted">
          {label}
          {about && <InfoTip>{about}</InfoTip>}
        </p>
        <p className="truncate text-title leading-tight font-semibold tracking-tight tabular-nums">{hover ? format(values[at]) : value}</p>
        {/* Always one line high, so the rows do not move when it fills in. */}
        <p className="h-4 truncate text-micro leading-4 text-fg-subtle tabular-nums">
          {hover ? clock(times[at]) : peak > 0 && values.length > 1 ? `peak ${format(peak)}` : (note ?? '')}
        </p>
      </div>
      <svg
          viewBox={`0 0 ${W} ${H}`}
          preserveAspectRatio="none"
          className={cn('h-9 min-w-0 flex-1', measured && 'cursor-crosshair', tone)}
          role="img"
          aria-label={measured ? `${label} over the range, peak ${format(peak)}` : `${label}: nothing measured in the range`}
          onMouseMove={(e) => {
            if (!measured) return
            const r = e.currentTarget.getBoundingClientRect()
            setAt(Math.round(((e.clientX - r.left) / r.width) * (values.length - 1)))
          }}
          onMouseLeave={() => setAt(null)}
        >
          <defs>
            <linearGradient id={fill} x1="0" x2="0" y1="0" y2="1">
              <stop offset="0%" stopColor="currentColor" stopOpacity={0.22} />
              <stop offset="100%" stopColor="currentColor" stopOpacity={0} />
            </linearGradient>
          </defs>
          <path d={area} fill={`url(#${fill})`} />
          {limit !== undefined && (
            <line x1={0} x2={W} y1={y(limit)} y2={y(limit)} stroke="var(--fg-subtle)" strokeDasharray="3 3" vectorEffect="non-scaling-stroke" />
          )}
          <path d={line} fill="none" stroke="currentColor" strokeWidth={1.5} vectorEffect="non-scaling-stroke" strokeLinejoin="round" />
          {!hover && measured && peak > 0 && <circle cx={peakAt * step} cy={y(peak)} r={2.5} fill="currentColor" vectorEffect="non-scaling-stroke" />}
          {hover && (
            <>
              <line x1={at * step} x2={at * step} y1={0} y2={H} stroke="var(--border-strong)" vectorEffect="non-scaling-stroke" />
              <circle cx={at * step} cy={y(values[at])} r={2.5} fill="currentColor" vectorEffect="non-scaling-stroke" />
            </>
          )}
        </svg>
    </div>
  )
}

// ---- replicas -----------------------------------------------------------------------------------

const replicaTone: Record<string, string> = { idle: 'bg-fg-subtle', healthy: 'bg-success', starting: 'bg-warning', exited: 'bg-fg-subtle', failed: 'bg-danger', unresponsive: 'bg-danger' }

/** Only when there is something to say: several replicas, or one that is not healthy. */
function Replicas({ ctx }: { ctx: ServicePanelContext }) {
  const nodes = useNodes(30_000)
  const replicas = replicasWithNodes(ctx.node.deployment, ctx.node.replicas ?? [], nodes.data)
  const spread = new Set(replicas.map((r) => r.node)).size > 1
  if (replicas.length < 2 && replicas.every((r) => r.state === 'healthy' && !r.oomKilled)) return null
  // A serverless function's instances come and go with its requests: Requests says what runs.
  if (ctx.node.config.source.type === 'code' && ctx.node.config.deploy.scale) return null
  return (
    <section>
      <Heading>Replicas</Heading>
      <ul className="-mx-2.5 text-body">
        {replicas.map((r, i) => (
          <li key={r.name} className="flex items-center gap-3 rounded-control px-2.5 py-2">
            <span
              className={cn('size-2 shrink-0 rounded-full', replicaTone[r.state] ?? 'bg-fg-subtle')}
              role="img"
              aria-label={r.oomKilled ? 'Out of memory' : r.state}
              title={r.oomKilled ? 'Out of memory' : r.state}
            />
            <span className="w-24 font-medium">Replica {(r.index >= 0 ? r.index : i) + 1}</span>
            {spread && r.node && (
              <span className="inline-flex w-28 min-w-0 items-center gap-1.5 text-fg-muted" title={`Runs on ${r.node}`}>
                <Server className="size-3.5 shrink-0" />
                <span className="truncate">{r.node}</span>
              </span>
            )}
            {/* The dot says healthy; words only for what needs them. */}
            <span className="min-w-0 flex-1 truncate text-fg-muted">
              {r.oomKilled ? <span className="text-danger">Out of memory</span> : r.state === 'healthy' && !r.detail ? '' : r.state}
              {r.detail ? ` · ${r.detail}` : ''}
            </span>
            <span className="text-fg-muted tabular-nums">{percent(r.cpuPercent)}</span>
            <span className="w-20 text-right text-fg-muted tabular-nums">{bytes(r.memoryBytes)}</span>
            <span className="w-24 text-right text-fg-subtle">
              {r.restarts ? `${r.restarts} ${r.restarts === 1 ? 'restart' : 'restarts'}` : `up ${relativeTime(r.startedAt).replace(/ ago$/, '')}`}
            </span>
          </li>
        ))}
      </ul>
    </section>
  )
}

// ---- recent deploys -----------------------------------------------------------------------------

/** The last three deployments as rows: a dot for how it went, what was deployed, and when. */
function RecentDeploys({ ctx, onOpen, onShowAll }: { ctx: ServicePanelContext; onOpen: (id: string) => void; onShowAll: () => void }) {
  const { service } = ctx.node
  const list = useDeployments(service.id, ctx.environment.id)
  const recent = (list.data ?? []).slice(0, 3)
  if (service.kind === 'bucket' || recent.length === 0) return null
  return (
    <section>
      <Heading
        aside={
          (list.data?.length ?? 0) > 3 && (
            <button type="button" onClick={onShowAll} className="text-caption text-fg-muted hover:text-fg">
              All deploys
            </button>
          )
        }
      >
        Deploys
      </Heading>
      <ul className="-mx-2.5">
        {recent.map((d) => {
          const info = deploymentStatusInfo(d.status)
          const reason = deploymentReason(d)
          return (
            <li key={d.id}>
              <button
                type="button"
                onClick={() => onOpen(d.id)}
                className="group flex w-full items-center gap-3 rounded-control px-2.5 py-2 text-left transition-colors hover:bg-surface-2"
              >
                <span
                  className={cn('size-2 shrink-0 rounded-full', d.status === 'active' ? 'bg-success' : dotTone[info.tone], info.busy && 'animate-pulse-dot')}
                  role="img"
                  aria-label={d.status === 'active' ? 'Live' : info.label}
                  title={d.status === 'active' ? 'Live' : info.label}
                />
                <span className="min-w-0 flex-1">
                  <span className="block truncate text-body">{sourceOf(d).title}</span>
                  <span className={cn('block truncate text-caption', reason?.danger ? 'text-danger' : 'text-fg-subtle')}>
                    {reason?.text ?? (
                      <>
                        <time dateTime={d.createdAt} title={absoluteTime(d.createdAt)}>
                          {relativeTime(d.createdAt)}
                        </time>{' '}
                        {triggerName(d.trigger)}
                      </>
                    )}
                  </span>
                </span>
                <ChevronRight className="size-4 shrink-0 text-fg-subtle opacity-0 transition-opacity group-hover:opacity-100" />
              </button>
            </li>
          )
        })}
      </ul>
    </section>
  )
}
