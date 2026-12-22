import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Link, useNavigate } from '@tanstack/react-router'
import { ArrowRight, ArrowUpRight, Ellipsis } from 'lucide-react'
import { useState, type ReactNode } from 'react'
import { toast } from 'sonner'
import { Page } from '@/components/Page'
import { ActionRow, Dot, Group, Groups, Row } from '@/components/Pane'
import { Button } from '@/components/ui/Button'
import { CopyButton } from '@/components/ui/CopyButton'
import { IconButton } from '@/components/ui/IconButton'
import { MenuContent, MenuItem, MenuRoot, MenuSeparator, MenuTrigger } from '@/components/ui/Menu'
import { Trend } from '@/components/ui/Trend'
import { api } from '@/lib/api'
import { cn } from '@/lib/cn'
import { describeSchedule } from '@/lib/cron'
import { domainCopy, domainHref, domainState, openHost, orderDomains, primaryDomain } from '@/lib/domainState'
import { bytes, count, megabytes, percent, relativeTime } from '@/lib/format'
import { activitySummary, useFunctionActivity } from '@/lib/functionActivity'
import { keys, useDeployments, useNodes, useTCPProxies } from '@/lib/queries'
import { replicasWithNodes } from '@/lib/replicas'
import { serves, serviceWord, toneBg } from '@/lib/status'
import type { Deployment } from '@/lib/types'
import { FunctionRequests } from '../functions/FunctionActivity'
import { attentionPlace, useOpenAttention } from './openAttention'
import { CronRuns } from './CronRuns'
import { useServiceActions } from './serviceActions'
import type { ServiceContext } from './ServicePage'

/**
 * What a service shows first (experience.md, "A service"): how it is, what happened when something
 * did, how to reach it, and how much it uses. Everything else has a place of its own.
 */
export function OverviewTab({ ctx, onShowLogs }: { ctx: ServiceContext; onShowLogs: () => void }) {
  const { service, config, attention, state } = ctx.node
  const serverless = config.source.type === 'code' && !!config.deploy.scale
  const openAttention = useOpenAttention(ctx.projectId)
  return (
    <Page>
      <Groups>
        <Head ctx={ctx} />
        <Failure ctx={ctx} onShowLogs={onShowLogs} />
        {(attention?.length ?? 0) > 0 && (
          <Group>
            {attention!.map((a) => (
              <Row key={a.kind + a.title} lead={<Dot tone="warning" />} title={a.title} note={a.detail} value={<span className="text-caption">{attentionPlace(a)}</span>} onPress={() => openAttention(service.id, a)} />
            ))}
          </Group>
        )}
        <Reach ctx={ctx} />
        {/* Nothing measures the runs of a cron job, and between them there is nothing to measure. */}
        {serves(state) && !config.deploy.cronSchedule && <Usage ctx={ctx} />}
        {config.deploy.cronSchedule && <CronRuns ctx={ctx} />}
        {serverless && serves(state) && <FunctionRequests ctx={ctx} />}
        <Replicas ctx={ctx} />
      </Groups>
    </Page>
  )
}

// ---- how it is --------------------------------------------------------------------------------

/** How long a state has held: "48 min". */
const held = (since: string | null | undefined) => (since ? relativeTime(since).replace(/ ago$/, '') : '')

function Head({ ctx }: { ctx: ServiceContext }) {
  const { service, config, deployment: d, domains, state, next } = ctx.node
  const { actions, dialogs } = useServiceActions(ctx.projectId, ctx.environment.id, ctx.node)
  // A serverless function says whether it runs now, from its gateway (ADR 0067).
  const fn = useFunctionActivity(service.id, ctx.environment.id, config.source.type === 'code' && !!config.deploy.scale).data
  const word = serviceWord(state)
  const domain = primaryDomain(domains)
  const schedule = config.deploy.cronSchedule
  const [first, ...rest] = actions
  // What there is to do before anything else can happen is a button; everything else waits in the menu.
  const lead = first && ['deploy', 'wake', 'run'].includes(first.id) ? first : null
  const aside = word.busy
    ? ''
    : schedule && serves(state)
      ? `${describeSchedule(schedule)} (UTC)`
      : state?.is === 'none' && !config.source.type
        ? 'Connect a repository or an image in Settings'
        : // How long its deployment is live says nothing of how long it has been idle.
          fn?.serverless
          ? ''
          : held(d?.status === 'active' ? (d.liveAt ?? d.startedAt) : (d?.finishedAt ?? d?.updatedAt))
  return (
    <header className="flex flex-wrap items-center gap-x-4 gap-y-4">
      <div className="flex min-w-0 flex-1 items-center gap-3.5">
        <span aria-hidden className={cn('size-3 shrink-0 rounded-full', toneBg[word.tone], word.busy && 'animate-pulse-dot')} />
        <h1 className="min-w-0 text-heading leading-tight font-semibold tracking-[-0.025em]">
          {word.busy ? word.label : fn?.serverless ? activitySummary(fn) : word.label}
          {aside && <span className="ml-3 text-lead font-normal tracking-normal text-fg-muted tabular-nums">{aside}</span>}
        </h1>
      </div>
      <div className="flex shrink-0 items-center gap-2">
        {next && !lead && (
          <Link
            to="/projects/$projectId"
            params={{ projectId: ctx.projectId }}
            search={(prev) => ({ ...prev, service: service.id, deployment: next.id })}
            className={openButton}
          >
            View Build
          </Link>
        )}
        {lead && (
          <Button variant="primary" loading={lead.pending} onClick={lead.run}>
            {lead.label}
          </Button>
        )}
        {domain && serves(state) && (
          <a href={domainHref(domain)} target="_blank" rel="noreferrer noopener" className={openButton}>
            Open
            <ArrowUpRight className="size-4 text-fg-muted" />
          </a>
        )}
        <MenuRoot>
          <MenuTrigger asChild>
            <IconButton label="More" tooltip={false} className="bg-surface-2 hover:bg-surface-3">
              <Ellipsis className="size-[18px]" />
            </IconButton>
          </MenuTrigger>
          <MenuContent>
            {(lead ? rest : actions).map((a, i, all) => (
              <span key={a.id}>
                {a.danger && i > 0 && !all[i - 1].danger && <MenuSeparator />}
                <MenuItem icon={a.icon} danger={a.danger} disabled={a.pending} onSelect={a.run}>
                  {a.label}
                </MenuItem>
              </span>
            ))}
          </MenuContent>
        </MenuRoot>
      </div>
      {dialogs}
    </header>
  )
}

const openButton = 'inline-flex h-9 items-center gap-1.5 rounded-full bg-surface-2 px-4 text-body font-medium transition-[background-color,scale] hover:bg-surface-3 active:scale-[0.98]'

// ---- what happened ----------------------------------------------------------------------------

/** Why it is down, or why its newest deployment did not take over, with the button to what mends it. */
function Failure({ ctx, onShowLogs }: { ctx: ServiceContext; onShowLogs: () => void }) {
  const { service, state, replicas, config, deployment } = ctx.node
  const down = state?.is === 'down'
  const failed = !down && !!state?.lastFailed && !state.doing
  const list = useDeployments(service.id, ctx.environment.id)
  const navigate = useNavigate()
  if (!down && !failed) return null
  const newest = list.data?.find((d) => d.status === 'failed' || d.status === 'crashed')
  const d: Deployment | null | undefined = down && (deployment?.status === 'failed' || deployment?.status === 'crashed') ? deployment : (newest ?? deployment)
  const oom = down && replicas?.some((r) => r.oomKilled)
  const reason = oom ? 'It ran out of memory.' : d?.statusDetail || 'It stopped without a message.'
  // Where it is mended, when the reason says it: the build's settings, or the memory limit.
  const fix = oom
    ? { section: 'scale', label: 'Raise Its Memory' }
    : /dockerfile|build\/start commands|build command|start command/i.test(d?.statusDetail ?? '') && config.source.type === 'repo'
      ? { section: 'build', label: 'Build Settings' }
      : null
  const go = (search: Record<string, unknown>) =>
    void navigate({ to: '/projects/$projectId', params: { projectId: ctx.projectId }, search: (prev) => ({ ...prev, service: service.id, ...search }) })
  return (
    <section role="alert" className="pane px-5 py-5">
      {failed && <h2 className="mb-1 text-body font-semibold">The last deployment failed</h2>}
      <p className="text-lead leading-relaxed break-words">{reason}</p>
      <div className="mt-4 flex flex-wrap gap-2">
        {fix && (
          <Button variant="primary" onClick={() => go({ tab: 'settings', section: fix.section })}>
            {fix.label}
          </Button>
        )}
        <Button variant={fix ? 'secondary' : 'primary'} onClick={() => (d ? go({ deployment: d.id }) : onShowLogs())}>
          View Logs
        </Button>
      </div>
    </section>
  )
}

// ---- how to reach it --------------------------------------------------------------------------

/** Its addresses, each to open and to copy. The private one shows only where nothing is public. */
function Reach({ ctx }: { ctx: ServiceContext }) {
  const { service, domains, config, state } = ctx.node
  const envId = ctx.environment.id
  const proxies = useTCPProxies(service.id, envId)
  const qc = useQueryClient()
  const [all, setAll] = useState(false)
  const generate = useMutation({
    mutationFn: () => api.createDomain(service.id, envId, {}),
    onSuccess: (dm) => {
      toast.success(`${dm.hostname} added`)
      void qc.invalidateQueries({ queryKey: keys.domains(service.id, envId) })
      void qc.invalidateQueries({ queryKey: keys.canvas(ctx.projectId, envId) })
    },
  })
  const ordered = orderDomains(domains)
  const shown = all ? ordered : ordered.slice(0, 3)
  const open = domains.length > 0 || (proxies.data?.length ?? 0) > 0
  const port = config.networking.port
  const privateHost = `${service.slug}.servera.internal${port ? `:${port}` : ''}`
  // A cron job answers nobody.
  if (config.deploy.cronSchedule && !open) return null
  if (state?.is === 'none' && !open) return null
  return (
    <Group>
      {shown.map((dm) => {
        const live = dm.dns?.state === 'live' || dm.dns?.state === 'local' || dm.dns?.state === 'unchecked'
        const word = domainState(dm)
        return (
          <Row
            key={dm.id}
            title={
              dm.hostname.startsWith('*.') ? (
                dm.hostname
              ) : (
                <a href={domainHref(dm)} target="_blank" rel="noreferrer noopener" className="hover:underline">
                  {openHost(dm)}
                </a>
              )
            }
            value={live ? undefined : <span className={word.tone === 'danger' ? 'text-danger' : 'text-warning'}>{word.label}</span>}
          >
            <Copy value={domainCopy(dm)} />
          </Row>
        )
      })}
      {ordered.length > 3 && !all && <ActionRow onPress={() => setAll(true)}>Show {ordered.length - 3} More</ActionRow>}
      {(proxies.data ?? []).map((p) => (
        <Row
          key={p.id}
          title={`${p.domain}:${p.publicPort}`}
          value={
            <span className="inline-flex items-center gap-1.5">
              <ArrowRight className="size-3.5 text-fg-subtle" aria-label="to port" />
              {p.applicationPort}
            </span>
          }
        >
          <Copy value={`${p.domain}:${p.publicPort}`} />
        </Row>
      ))}
      {!open && (
        <Row title={privateHost} value="Private">
          {service.kind === 'app' && (
            <Button size="sm" loading={generate.isPending} onClick={() => generate.mutate()}>
              Add Address
            </Button>
          )}
          <Copy value={privateHost} />
        </Row>
      )}
    </Group>
  )
}

const Copy = ({ value }: { value: string }) => (
  <span className="-mr-2">
    <CopyButton value={value} label={`Copy ${value}`} />
  </span>
)

// ---- how much it uses -------------------------------------------------------------------------

/** Requests, CPU and memory over the last day: a word, its figure and its line. */
function Usage({ ctx }: { ctx: ServiceContext }) {
  const { service, config, domains, cpuPercent, memoryMB } = ctx.node
  const envId = ctx.environment.id
  const hasHTTP = service.kind !== 'database' && domains.length > 0
  const metrics = useQuery({
    queryKey: keys.serviceMetrics(service.id, envId, '24h'),
    queryFn: () => api.serviceMetrics(service.id, envId, '24h'),
    refetchInterval: 60_000,
  })
  const http = useQuery({
    queryKey: keys.httpMetrics(service.id, envId, '24h'),
    queryFn: () => api.httpMetrics(service.id, envId, '24h'),
    refetchInterval: 30_000,
    enabled: hasHTTP,
  })
  const pts = metrics.data?.points ?? []
  const hp = http.data?.points ?? []
  const { memoryMB: limitMB, cpus } = config.deploy.resources
  return (
    <section aria-label="Usage over the last day" className={cn('grid grid-cols-2 gap-3', hasHTTP && 'max-sm:*:first:col-span-2 sm:grid-cols-3')}>
      {hasHTTP && (
        <Tile>
          <Trend label="Requests" value={count(http.data?.summary.requests ?? 0)} times={hp.map((p) => p.ts)} values={hp.map((p) => p.requests)} format={(v) => count(Math.round(v))} />
        </Tile>
      )}
      <Tile>
        <Trend label="CPU" value={percent(cpuPercent)} times={pts.map((p) => p.ts)} values={pts.map((p) => p.cpuPercent)} limit={cpus ? cpus * 100 : undefined} format={percent} />
      </Tile>
      <Tile>
        <Trend
          label="Memory"
          value={megabytes(memoryMB)}
          times={pts.map((p) => p.ts)}
          values={pts.map((p) => p.memoryBytes / 2 ** 20)}
          limit={limitMB || undefined}
          format={(v) => megabytes(v)}
        />
      </Tile>
    </section>
  )
}

const Tile = ({ children }: { children: ReactNode }) => <div className="pane overflow-hidden px-5 pt-4 [&_svg]:-mx-5 [&_svg]:w-[calc(100%+2.5rem)]">{children}</div>

// ---- replicas ---------------------------------------------------------------------------------

/** Only the replicas that are not well, while the others keep it online. */
function Replicas({ ctx }: { ctx: ServiceContext }) {
  const nodes = useNodes(30_000)
  const { deployment, config, state } = ctx.node
  const replicas = replicasWithNodes(deployment, ctx.node.replicas ?? [], nodes.data)
  // A serverless function's instances come and go with its requests: Requests says what runs.
  if ((config.source.type === 'code' && config.deploy.scale) || !serves(state) || replicas.length < 2) return null
  const unwell = replicas.map((r, i) => ({ ...r, n: (r.index >= 0 ? r.index : i) + 1 })).filter((r) => r.oomKilled || !['healthy', 'idle'].includes(r.state))
  if (unwell.length === 0) return null
  return (
    <Group>
      {unwell.map((r) => (
        <Row
          key={r.name}
          lead={<Dot tone={r.state === 'starting' ? 'warning' : 'danger'} />}
          title={`Replica ${r.n}${r.node ? ` on ${r.node}` : ''}`}
          note={[r.oomKilled ? 'Out of memory' : r.state, r.detail].filter(Boolean).join(': ')}
          value={r.state === 'starting' ? undefined : bytes(r.memoryBytes)}
        />
      ))}
    </Group>
  )
}
