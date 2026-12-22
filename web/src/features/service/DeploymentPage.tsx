import { useQuery } from '@tanstack/react-query'
import { useNavigate } from '@tanstack/react-router'
import { Download, Ellipsis, Search, SlidersHorizontal, X } from 'lucide-react'
import { useEffect, useEffectEvent, useRef, useState, type ReactNode, type Ref } from 'react'
import { Closer } from '@/components/Closer'
import { Group, Row } from '@/components/Pane'
import { Button } from '@/components/ui/Button'
import { DialogContent, DialogFooter, DialogRoot } from '@/components/ui/Dialog'
import { DoneButton } from '@/components/ui/DoneButton'
import { PageError } from '@/components/ui/EmptyState'
import { IconButton } from '@/components/ui/IconButton'
import { Input } from '@/components/ui/Input'
import { LinkButton } from '@/components/ui/LinkButton'
import { MenuContent, MenuItem, MenuRoot, MenuSeparator, MenuTrigger } from '@/components/ui/Menu'
import { Skeleton } from '@/components/ui/Skeleton'
import { api, errorMessage, isApiError } from '@/lib/api'
import { useCopy } from '@/lib/clipboard'
import { cn } from '@/lib/cn'
import { sourceOf } from '@/lib/deploymentSource'
import { domainHref, primaryDomain } from '@/lib/domainState'
import { absoluteTime, duration, relativeTime, stopwatch } from '@/lib/format'
import { useDeploymentLogs } from '@/lib/logStreams'
import { isTypingTarget, overlayOpen, stayInField } from '@/lib/platform'
import { keys, useDeployments, useVariables } from '@/lib/queries'
import { isInProgress, moveProgress } from '@/lib/status'
import type { Deployment, ServiceConfig } from '@/lib/types'
import { useNow } from '@/lib/useNow'
import { DeploymentLog, type DeploymentLogHandle } from './DeploymentLog'
import { asideOf, canGoAnyway, imageOf, meantPublic, problemOf, reachOf, runningSince, settingsOf, shownSecrets, stepsOf, titleOf, waitsFor, wasLive, wasStopped, whoOf, wordOf, type Fix, type Step } from './deployment'
import { useDeploymentActions } from './deploymentActions'
import { DeployRing } from './DeployRing'
import { FixButton } from './FixButton'
import type { ServiceContext } from './ServicePage'
import { usePeople } from './usePeople'

interface Props {
  ctx: ServiceContext
  deploymentId: string
  /** Its address was opened with the page under it. */
  atOnce: boolean
  /** Another deployment takes its place: the one a press here began. */
  onOpen: (id: string) => void
  onClose: () => void
}

/** One deployment, a step closer (experience.md, "Deployments"): how it is, how it got there, and its log. */
export function DeploymentPage(props: Props) {
  const [attempt, setAttempt] = useState(0)
  return <Opened key={attempt} {...props} onRetry={() => setAttempt((n) => n + 1)} />
}

/** The stream ends with the deployment; what happens to it after (replaced, stopped) is in the list. */
const newer = (a: Deployment | null, b: Deployment | undefined) => (!a ? b : !b ? a : Date.parse(b.updatedAt) > Date.parse(a.updatedAt) ? b : a)

function Opened({ ctx, deploymentId, atOnce, onOpen, onClose, onRetry }: Props & { onRetry: () => void }) {
  const { service, domains } = ctx.node
  const list = useDeployments(service.id, ctx.environment.id)
  const { lines, deployment: streamed, state } = useDeploymentLogs(deploymentId)
  const known = newer(streamed, list.data?.find((x) => x.id === deploymentId))
  // A stream that is refused does not say why.
  const alone = useQuery({ queryKey: keys.deployment(deploymentId), queryFn: () => api.deployment(deploymentId), enabled: !known && (state === 'error' || state === 'ended'), retry: false })
  const d = known ?? alone.data?.deployment
  // Which of them are meant to be public is said with the variables.
  const variables = useVariables(service.id, ctx.environment.id, d?.status === 'active' && !!d.check?.leaks)
  const person = usePeople(ctx.projectId, d ? [d] : [])
  const actions = useDeploymentActions(ctx, (started) => onOpen(started.id))
  const log = useRef<DeploymentLogHandle>(null)
  const field = useRef<HTMLInputElement>(null)
  const [query, setQuery] = useState<string | null>(null)
  const [settings, setSettings] = useState(false)

  const search = () => {
    setQuery((q) => q ?? '')
    field.current?.focus()
  }
  const onKey = useEffectEvent((e: KeyboardEvent) => {
    if (e.key !== '/' || e.metaKey || e.ctrlKey || isTypingTarget(e.target) || overlayOpen()) return
    e.preventDefault()
    search()
  })
  useEffect(() => {
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [])

  if (!d) {
    return (
      <Closer title="" atOnce={atOnce} onClose={onClose}>
        {alone.error &&
          (isApiError(alone.error) && alone.error.status === 404 ? (
            <PageError title="There is no such deployment" className="h-full" />
          ) : (
            <PageError title="This deployment could not be read" message={errorMessage(alone.error)} onRetry={onRetry} className="h-full" />
          ))}
      </Closer>
    )
  }

  const busy = isInProgress(d.status)
  const problem = problemOf(d)
  const steps = stepsOf(d, lines)
  const domain = d.status === 'active' ? primaryDomain(domains) : undefined
  const newest = d.status === 'active' || d.status === 'crashed' || (!list.data?.some((x) => x.status === 'active' || x.status === 'crashed') && list.data?.[0]?.id === d.id)
  const anyway = canGoAnyway(d, list.data ?? [])
  const open = anyway ? meantPublic(d) : []
  const shown = shownSecrets(d, variables.data?.public)
  // The one thing to do next, by how it is; everything else waits in the menu.
  const next = busy ? 'cancel' : domain ? 'open' : d.status === 'active' ? undefined : !problem && wasLive(d) && !wasStopped(d) ? 'putBack' : open.length > 0 ? 'publish' : anyway ? 'anyway' : 'redeploy'
  const main =
    next === 'open' ? (
      <LinkButton href={domainHref(domain!)}>Open</LinkButton>
    ) : !actions.canDeploy || problem || !next ? null : next === 'cancel' ? (
      <Next is={next} loading={actions.pending.cancel} onPress={() => actions.cancel(d)}>
        Cancel
      </Next>
    ) : (
      <Next is={next} loading={actions.pending.again} onPress={() => (next === 'putBack' ? actions.putBack(d) : actions.redeploy(d))}>
        {next === 'putBack' ? 'Put This One Back' : actions.againLabel(d)}
      </Next>
    )
  const menu = (
    <MenuRoot>
      <MenuTrigger asChild>
        <IconButton label="More" tooltip={false} className="bg-surface-2 hover:bg-surface-3">
          <Ellipsis className="size-[18px]" />
        </IconButton>
      </MenuTrigger>
      <MenuContent onCloseAutoFocus={stayInField}>
        {actions.items(d, { newest, anyway, beside: next === 'open' ? undefined : next })}
        <MenuSeparator />
        {/* The menu lets go of the focus a moment after the press. */}
        <MenuItem icon={<Search />} disabled={lines.length === 0} onSelect={() => requestAnimationFrame(search)}>
          Search Log
        </MenuItem>
        <MenuItem icon={<Download />} disabled={lines.length === 0} onSelect={() => download(`${service.slug}-${d.source.commit?.slice(0, 7) ?? d.id.slice(0, 8)}.txt`, lines.map((l) => `${l.ts} ${l.line}`).join('\n'))}>
          Download Log
        </MenuItem>
        <MenuItem icon={<SlidersHorizontal />} onSelect={() => setSettings(true)}>
          Settings Used…
        </MenuItem>
      </MenuContent>
    </MenuRoot>
  )

  const title = titleOf(d, person(d))
  const who = whoOf(d, person(d))
  const facts = <Facts d={d} who={who === title ? '' : who} />
  return (
    <Closer
      title={
        <span className="block leading-tight" title={imageOf(d) || undefined}>
          <span className="block truncate max-sm:line-clamp-2 max-sm:whitespace-normal">{title}</span>
          <span className="mt-0.5 block truncate text-caption font-normal text-fg-muted max-sm:hidden">{facts}</span>
        </span>
      }
      aside={
        <>
          <span className="contents max-sm:hidden">{main}</span>
          {menu}
        </>
      }
      atOnce={atOnce}
      onClose={onClose}
    >
      <div className="flex h-full flex-col">
        <Head d={d} steps={steps} main={main} facts={facts}>
          {problem && (
            <>
              {problem.detail && (
                <p className="mt-1 max-w-[680px] text-lead leading-relaxed break-words">
                  {problem.detail}
                  {anyway && list.data?.some((x) => x.status === 'active') && ' Visitors still have the version before.'}
                </p>
              )}
              {problem.line && <p className="mt-1.5 max-w-[880px] font-mono text-caption leading-relaxed break-words">{problem.line}</p>}
              <Mend ctx={ctx} d={d} fix={problem.fix} anyway={anyway} keys={open} actions={actions} />
            </>
          )}
          {variables.data && shown.length > 0 && (
            <>
              {shown.map((l) => (
                <p key={l.name} className="mt-1 max-w-[680px] text-lead leading-relaxed break-words text-warning">
                  {l.name === '.git' ? 'The source code can be read in /.git.' : `${l.name} can be read in ${l.path}.`}
                </p>
              ))}
              {actions.canDeploy && shown.length <= 2 && shown.every((l) => l.name !== '.git') && (
                <div className="mt-3">
                  <Publish names={shown.map((l) => l.name)} actions={actions} />
                </div>
              )}
            </>
          )}
        </Head>
        <div className="flex min-h-8 flex-wrap items-center gap-x-5 gap-y-2 px-5 pt-1 sm:pr-6 sm:pl-15">
          <Steps steps={steps} onShow={(seq) => log.current?.show(seq)} />
          {query !== null && <LogSearch ref={field} value={query} onChange={setQuery} onClose={() => setQuery(null)} />}
        </div>
        <DeploymentLog
          ref={log}
          lines={lines}
          query={query ?? ''}
          empty={
            state === 'error' ? (
              <p className="px-5 text-body text-fg-muted sm:pl-15">
                The log could not be read.{' '}
                <button type="button" onClick={onRetry} className="font-medium text-fg underline underline-offset-2">
                  Try Again
                </button>
              </p>
            ) : state !== 'ended' && d.buildStartedAt ? (
              <LogShape />
            ) : null
          }
        />
      </div>
      <SettingsDialog open={settings} onOpenChange={setSettings} then={d.config} now={ctx.node.config} />
      {actions.dialogs}
    </Closer>
  )
}

/**
 * A press can put the opposite in its own place, Cancel where Redeploy was: the second half of a double
 * click is not meant for that one.
 */
function Next({ is, loading, onPress, children }: { is: string; loading: boolean; onPress: () => void; children: ReactNode }) {
  const since = useRef(0)
  useEffect(() => {
    since.current = Date.now()
  }, [is])
  return (
    <Button loading={loading} onClick={() => Date.now() - since.current > 600 && onPress()}>
      {children}
    </Button>
  )
}

function download(name: string, text: string) {
  const url = URL.createObjectURL(new Blob([text], { type: 'text/plain' }))
  const a = document.createElement('a')
  a.href = url
  a.download = name
  a.click()
  URL.revokeObjectURL(url)
}

// ---- how it is ----------------------------------------------------------------------------------

/** Its ring and its word, or what went wrong with it. On a phone what the bar has no room for is here. */
function Head({ d, steps, main, facts, children }: { d: Deployment; steps: Step[]; main: ReactNode; facts: ReactNode; children: ReactNode }) {
  const word = wordOf(d)
  const problem = problemOf(d)
  const now = useNow(word.busy ? 1000 : 30_000)
  const aside = word.busy ? stopwatch(now - runningSince(d)) : asideOf(d, now)
  const tone = problem ? (problem.held ? 'warning' : 'danger') : word.tone
  const reach = word.busy ? (d.status === 'moving' ? moveProgress(d.statusDetail) : null) : problem ? reachOf(steps) : d.status === 'active' || wasLive(d) ? 1 : reachOf(steps)
  // What is waited for, while it waits.
  const waits = d.status === 'waiting' || d.status === 'moving' ? waitsFor(d) : ''
  const says = problem?.title ?? word.label
  // A change is seen; what it says as the page opens is simply there.
  const [first] = useState(says)
  return (
    <header className="grid max-h-[50%] shrink-0 grid-cols-[36px_1fr] gap-x-2 overflow-y-auto px-3 pt-2 pb-3 sm:px-4">
      <span className="flex h-9 items-center justify-center">
        <DeployRing tone={tone} busy={word.busy} reach={reach} />
      </span>
      <div className="min-w-0">
        <div className="flex min-h-9 items-center gap-3">
          <h3 className="flex min-w-0 flex-1 flex-wrap items-baseline gap-x-3 text-heading leading-tight font-semibold tracking-[-0.025em]">
            <span key={says} role="status" className={cn(says !== first && 'animate-label-in')}>
              {says}
            </span>
            {aside && <span className="text-lead font-normal tracking-normal text-fg-muted tabular-nums">{aside}</span>}
          </h3>
          <span className="contents sm:hidden">{main}</span>
        </div>
        {children}
        {waits && <p className="mt-1 text-lead text-fg-muted">{waits}</p>}
        <p className="mt-2 text-body text-fg-muted sm:hidden">{facts}</p>
      </div>
    </header>
  )
}

/** Who deployed it, from where, and when. */
function Facts({ d, who }: { d: Deployment; who: string }) {
  const src = sourceOf(d)
  const now = useNow(30_000)
  const busy = isInProgress(d.status)
  const author = d.source.authorName && d.trigger !== 'push' ? `${src.repo}, by ${d.source.authorName}` : src.repo
  const parts: Array<[string, ReactNode]> = [
    ['who', who],
    ['branch', src.branch],
    [
      'commit',
      src.commitUrl ? (
        <a href={src.commitUrl} target="_blank" rel="noreferrer noopener" title={author} className="font-mono hover:text-fg hover:underline">
          {src.sha}
        </a>
      ) : (
        src.sha && <span className="font-mono">{src.sha}</span>
      ),
    ],
    [
      'when',
      // While it runs its clock says it, unless the line would be empty until then.
      (!busy || !who) && (
        <time dateTime={d.createdAt} title={absoluteTime(d.createdAt)}>
          {relativeTime(d.createdAt, now)}
        </time>
      ),
    ],
  ]
  return parts
    .filter(([, v]) => v)
    .map(([k, v], i) => (
      <span key={k} className={cn(k === 'branch' && 'max-sm:hidden')}>
        {i > 0 && ' · '}
        <span className="inline-block">{v}</span>
      </span>
    ))
}

type Actions = ReturnType<typeof useDeploymentActions>

function Publish({ names, held, actions }: { names: string[]; held?: Deployment; actions: Actions }) {
  return (
    <Button loading={actions.pending.publish} onClick={() => actions.publish(names, held)}>
      {names.length > 1 ? 'They’re' : 'It’s'} Meant to Be Public
    </Button>
  )
}

/** The way to what mends it, then another try. A key that may be public has one button; the rest is in the menu. */
function Mend({ ctx, d, fix, anyway, keys, actions }: { ctx: ServiceContext; d: Deployment; fix: Fix | undefined; anyway: boolean; keys: string[]; actions: Actions }) {
  const navigate = useNavigate()
  const logs = () => void navigate({ to: '/projects/$projectId', params: { projectId: ctx.projectId }, search: (prev) => ({ ...prev, deployment: undefined, tab: 'logs' }) })
  return (
    <div className="mt-3 flex flex-wrap gap-2 empty:hidden">
      <FixButton ctx={ctx} d={d} fix={fix} actions={actions} />
      {/* What a running one printed is in the service's log, not in its deployment's. */}
      {d.status === 'crashed' && <Button onClick={logs}>View Logs</Button>}
      {actions.canDeploy && keys.length > 0 && <Publish names={keys} held={d} actions={actions} />}
      {actions.canDeploy && keys.length === 0 && (
        <Button loading={actions.pending.again} onClick={() => (anyway ? actions.anyway(d) : actions.redeploy(d))}>
          {anyway || d.status === 'skipped' ? 'Deploy Anyway' : 'Redeploy'}
        </Button>
      )}
    </div>
  )
}

// ---- how it got there ---------------------------------------------------------------------------

const stepInk: Record<Step['state'], string> = { done: 'text-fg', now: 'text-warning', later: 'text-fg-subtle', failed: 'text-danger', held: 'text-warning', stopped: 'text-fg-muted' }

/** Its steps and how long each took. A press brings the step's first line up. */
function Steps({ steps, onShow }: { steps: Step[]; onShow: (seq: number) => void }) {
  return (
    <ol aria-label="Steps" className="flex flex-wrap items-center gap-x-5 text-body tabular-nums empty:hidden">
      {steps.map((s) => (
        <li key={s.id} aria-current={s.state === 'now' ? 'step' : undefined}>
          <button type="button" disabled={s.seq === undefined} onClick={() => s.seq !== undefined && onShow(s.seq)} className="group -mx-1.5 rounded-xs px-1.5 py-1">
            <span className={cn('font-medium transition-colors', stepInk[s.state])}>{s.label}</span>
            {!!s.took && s.took >= 100 && <span className="ml-1.5 text-fg-muted transition-colors animate-fade-in group-enabled:group-hover:text-fg">{duration(s.took)}</span>}
          </button>
        </li>
      ))}
    </ol>
  )
}

function LogSearch({ ref, value, onChange, onClose }: { ref: Ref<HTMLInputElement>; value: string; onChange: (v: string) => void; onClose: () => void }) {
  return (
    <span className="relative ml-auto w-full animate-fade-in sm:w-72">
      <Search className="pointer-events-none absolute top-1/2 left-3 size-4 -translate-y-1/2 text-fg-subtle" aria-hidden />
      <Input
        ref={ref}
        autoFocus
        data-escape
        aria-label="Search log"
        placeholder="Search log"
        value={value}
        onChange={(e) => onChange(e.target.value)}
        onKeyDown={(e) => e.key === 'Escape' && onClose()}
        className="h-9 pr-9 pl-9"
      />
      <button type="button" aria-label="Close search" onClick={onClose} className="absolute top-1/2 right-1 inline-flex size-7 -translate-y-1/2 items-center justify-center rounded-full text-fg-muted transition-colors hover:text-fg">
        <X className="size-4" />
      </button>
    </span>
  )
}

/** Lines on their way. */
function LogShape() {
  return (
    <div role="status" aria-label="Loading" className="flex flex-col gap-2.5 px-5 pt-1 animate-appear sm:pl-15">
      {['w-64', 'w-80', 'w-52', 'w-96', 'w-72'].map((w) => (
        <Skeleton key={w} className={cn('h-2.5 max-w-full', w)} />
      ))}
    </div>
  )
}

// ---- its settings -------------------------------------------------------------------------------

/** The settings it ran with, and what each is now where that differs: what putting it back would change. */
function SettingsDialog({ open, onOpenChange, then, now }: { open: boolean; onOpenChange: (open: boolean) => void; then: ServiceConfig; now: ServiceConfig }) {
  const { copied, copy } = useCopy(JSON.stringify(then, null, 2))
  const rows = settingsOf(then, now)
  return (
    <DialogRoot open={open} onOpenChange={onOpenChange}>
      <DialogContent title="Settings Used">
        <Group>
          {rows.length === 0 && <Row title="Everything is automatic" />}
          {rows.map((r) => (
            <Row
              key={r.name}
              title={r.name}
              note={r.now && `Now ${r.now}`}
              value={
                <span className="block max-w-[260px] truncate max-sm:max-w-[160px]" title={r.value}>
                  {r.value}
                </span>
              }
            />
          ))}
        </Group>
        <DialogFooter>
          <DoneButton done={copied} doneLabel="Copied" onClick={copy}>
            Copy as JSON
          </DoneButton>
        </DialogFooter>
      </DialogContent>
    </DialogRoot>
  )
}
