import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { ExternalLink, RefreshCw } from 'lucide-react'
import { useEffect, useLayoutEffect, useRef, useState, type ReactNode } from 'react'
import { UpgradeCelebration, UpgradeProgress } from './UpgradeFlow'
import { upgradedJustNow, type Upgraded } from '@/lib/upgrade'
import { Button } from '@/components/ui/Button'
import { ConfirmDialog } from '@/components/ui/ConfirmDialog'
import { CodeBlock } from '@/components/ui/CopyField'
import { DoneButton } from '@/components/ui/DoneButton'
import { ErrorState } from '@/components/ui/EmptyState'
import { Markdown } from '@/components/ui/Markdown'
import { SkeletonRows } from '@/components/ui/Skeleton'
import { api, errorMessage } from '@/lib/api'
import { cn } from '@/lib/cn'
import { absoluteDate, absoluteTime, relativeTime } from '@/lib/format'
import { useFlash } from '@/lib/motion'
import { keys, versionQuery } from '@/lib/queries'
import type { Release, UpgradeInfo, VersionInfo } from '@/lib/types'
import { listClass, Section } from '@/components/OldPane'
import { noIdentity } from '@/lib/identity'
import { Identity } from './Identity'

const isRelease = (v: string) => /^v?\d+\.\d+\.\d+/.test(v)
const same = (a: string, b: string) => a.replace(/^v/, '') === b.replace(/^v/, '')

/**
 * Settings → Updates: whether Servera is up to date, the newest release's notes, each server's agent,
 * and the last upgrade. Upgrade (ADR 0022) backs up, switches and checks Servera, and goes back on
 * its own if the new version does not start; the dashboard loses its connection while Servera
 * restarts and picks up the result when it is back. The same upgrade runs from a terminal (ADR 0021).
 */
export function UpdatesSection() {
  const qc = useQueryClient()
  const [started, setStarted] = useState<string | null>(null) // the version an upgrade from here goes to
  const upgrade = useQuery({
    queryKey: keys.upgrade,
    queryFn: api.upgradeInfo,
    // While an upgrade runs, ask often; Servera restarting answers with errors, which are retried.
    refetchInterval: (q) => (started || underWay(q.state.data) ? 2000 : false),
    retry: started ? true : 1,
    retryDelay: 2000,
  })
  const u = upgrade.data
  const watching = !!started || underWay(u)
  const version = useQuery({ ...versionQuery, refetchInterval: watching ? 3000 : false, retry: watching ? true : 3 })
  const v = version.data
  const target = started ?? u?.plan?.version ?? u?.status?.version ?? v?.latest?.version ?? ''
  const restarting = watching && (upgrade.isRefetchError || version.isRefetchError)

  // A newer release found by a check (here or on the hour) can be upgraded to: ask again whether
  // the button can, instead of keeping an answer from before it was known.
  const latestVersion = v?.latest?.version
  useEffect(() => {
    if (latestVersion) void qc.invalidateQueries({ queryKey: keys.upgrade })
  }, [latestVersion, qc])

  // The new version answers: load its own dashboard, which carries on and celebrates (ADR 0070).
  if (v) loadedVersion ??= v.current // the first answer this page got: the version it was loaded with
  useEffect(() => {
    if (v && v.current !== loadedVersion) window.location.reload()
  }, [v])

  // The upgrade to celebrate, decided once, before reading the notes marks it seen.
  // Decided once the upgrade is over: the new version may still be finishing (its health check, the
  // other servers) when this page loads it.
  // A page about to load the new version leaves both to that version's page.
  const [done, setDone] = useState<Upgraded | null | undefined>(undefined)
  const mine = !!v && v.current === loadedVersion
  if (done === undefined && v && u && !watching && mine) setDone(upgradedJustNow(v, u))
  const notes = useRef<HTMLDivElement>(null)

  // Reading the new version's notes here closes the dashboard's "Updated" notice (ADR 0069).
  const seen = useMutation({ mutationFn: api.dismissUpdateNotice, onSuccess: (fresh) => qc.setQueryData(keys.version, fresh) })
  // Only after deciding whether to celebrate: marking it seen first would leave nothing to celebrate.
  const upgradedUnseen = done !== undefined && v && !v.updateAvailable && v.installed && v.upgradedAt && v.notice.seen !== v.current
  useEffect(() => {
    if (upgradedUnseen && v && !seen.isPending && !seen.isSuccess) seen.mutate({ seen: v.current })
  }, [upgradedUnseen, v, seen])

  if (version.isPending) return <SkeletonRows rows={3} />
  if (version.error && !watching) return <ErrorState message={errorMessage(version.error)} onRetry={() => void version.refetch()} />
  const vv = v!
  const failed = u?.status && !started && (u.stale || u.status.state === 'failed' || u.status.state === 'rolled-back')
  const running = watching && !failed && !(u?.plan?.phase === 'failed' && !started)
  const latest = vv.latest
  const others = (u?.nodes ?? []).filter((n) => !n.controlPlane).length

  return (
    <div className="flex flex-col gap-10">
      {running ? (
        <UpgradeProgress u={u} restarting={restarting} target={target} others={others} />
      ) : done ? (
        <UpgradeCelebration done={done} onNotes={() => notes.current?.scrollIntoView({ behavior: 'smooth', block: 'start' })} />
      ) : (
        <Status v={vv} u={u} running={false} restarting={false} onStarted={() => setStarted(vv.latest?.version ?? null)} />
      )}

      {running && u?.status && <LogSection log={u.status.log} />}
      <div ref={notes} className="contents" />

      {/* Every release an upgrade brings, newest first; when up to date, the running one's (ADR 0069). */}
      {vv.updateAvailable && latest && !running
        ? (vv.behind.length > 0 ? vv.behind : [latest]).map((r) => (
            <ReleaseNotes key={r.version} release={r} info={`Released ${absoluteDate(r.publishedAt)}. Read it for anything to do before upgrading.`} />
          ))
        : vv.installed &&
          !running && (
            <ReleaseNotes
              release={vv.installed}
              info={vv.upgradedAt ? `Installed ${absoluteDate(vv.upgradedAt)}; released ${absoluteDate(vv.installed.publishedAt)}.` : `Released ${absoluteDate(vv.installed.publishedAt)}.`}
            />
          )}

      {u && u.nodes.length > 1 && <Servers v={vv} u={u} />}

      {u?.status && !running && <LastUpgrade u={u} current={vv.current} />}

      {vv.updateAvailable && latest && vv.command && !running && <Terminal v={vv} others={(u?.nodes.length ?? 1) - 1} />}
    </div>
  )
}


type Tone = 'success' | 'change' | 'warning' | 'danger' | 'neutral'
const dot: Record<Tone, string> = {
  success: 'bg-success',
  change: 'bg-change',
  warning: 'bg-warning',
  danger: 'bg-danger',
  neutral: 'bg-fg-subtle',
}

/** One line on where this installation stands, with the one thing to do about it. */
function Status({
  v,
  u,
  running,
  restarting,
  onStarted,
}: {
  v: VersionInfo
  u: UpgradeInfo | undefined
  running: boolean
  restarting: boolean
  onStarted: () => void
}) {
  const qc = useQueryClient()
  const [checked, flashChecked] = useFlash()
  const check = useMutation({
    mutationFn: api.checkVersion,
    // The section shows a failure itself.
    meta: { silent: true },
    onSuccess: (fresh) => {
      qc.setQueryData(keys.version, fresh)
      flashChecked()
    },
  })
  const [confirm, setConfirm] = useState(false)
  const [id, setId] = useState(noIdentity)
  const start = useMutation({
    mutationFn: () => api.startUpgrade(v.latest!.version, id.password, id.code),
    // The dialog shows a failure itself.
    meta: { silent: true },
    onSuccess: () => {
      setConfirm(false)
      setId(noIdentity)
      onStarted()
      void qc.invalidateQueries({ queryKey: keys.upgrade })
    },
  })

  const st = u?.status
  const failedRecently = st && !running && (u.stale || st.state === 'failed' || st.state === 'rolled-back') && same(st.from || v.current, v.current)
  const checkError = check.error ? errorMessage(check.error) : v.checkError
  // Servera moved with the last upgrade; one of the other servers did not (ADR 0070).
  const behind = u?.plan?.phase === 'failed' && same(u.plan.version, v.current)

  let tone: Tone
  let line: ReactNode
  let detail: ReactNode
  let action: ReactNode = null
  if (running && st) {
    tone = 'change'
    line = (
      <>
        Upgrading to {st.version}
        <span className="text-lead font-normal text-fg-muted">· from {st.from || v.current}</span>
      </>
    )
    detail = restarting ? 'Servera is restarting on the new version; this page reconnects on its own.' : `${st.step}. Started ${relativeTime(st.startedAt)}; you can leave this page.`
  } else if (failedRecently && st) {
    tone = u.stale || st.state === 'failed' ? 'danger' : 'warning'
    line = (
      <>
        {u.stale || st.state === 'failed' ? `The upgrade to ${st.version} did not finish` : `The upgrade to ${st.version} failed`}
        <span className="text-lead font-normal text-fg-muted">· {st.state === 'rolled-back' ? 'back on' : 'you run'} {v.current}</span>
      </>
    )
    detail = u.stale ? 'It stopped reporting progress. Check the server, and the log below.' : st.detail || 'See the log below.'
    if (v.updateAvailable && u.available && !u.stale)
      action = (
        <Button variant="primary" onClick={() => setConfirm(true)}>
          Try Again
        </Button>
      )
  } else if (v.updateAvailable && v.latest) {
    // Two releases behind, or a security fix, cannot wait (ADR 0069). A server left behind by the
    // last upgrade does not stand in the way: this one moves it too.
    tone = v.mustUpdate || behind ? 'warning' : 'change'
    line = (
      <>
        {v.latest.version} is available
        <span className="text-lead font-normal text-fg-muted">· you run {v.current}</span>
      </>
    )
    detail = u?.available
      ? behind
        ? `Not every server runs ${v.current} yet: upgrading moves them too.`
        : u.runningDeploys > 0
          ? `${u.runningDeploys === 1 ? 'A deploy is running' : `${u.runningDeploys} deploys are running`}: upgrading now restarts ${u.runningDeploys === 1 ? 'it' : 'them'}.`
          : 'Servera backs up its database first and goes back on its own if the new version does not start. Apps keep running.'
      : (u?.reason ?? 'Checking whether this server can upgrade itself…')
    if (u?.available)
      action = (
        <Button variant="primary" onClick={() => setConfirm(true)}>
          Upgrade
        </Button>
      )
  } else if (behind && u?.plan) {
    // Servera moved; one of the other servers did not (ADR 0070).
    tone = 'warning'
    line = (
      <>
        Not every server runs {v.current}
        <span className="text-lead font-normal text-fg-muted">· Servera does</span>
      </>
    )
    detail = u.plan.detail ? `${u.plan.detail}. Upgrade the rest under Servers.` : 'Upgrade the rest under Servers.'
  } else if (!v.checkEnabled) {
    tone = 'neutral'
    line = (
      <>
        {isRelease(v.current) ? 'Update checks are off' : 'A development build'}
        <span className="font-mono text-lead font-normal text-fg-muted">· {v.current}</span>
      </>
    )
    detail = isRelease(v.current) ? 'SERVERA_UPDATE_CHECK=off on this installation.' : 'There is no release to compare it with.'
  } else {
    tone = checkError ? 'warning' : v.checkedAt ? 'success' : 'neutral'
    line = (
      <>
        {checkError ? 'Could not check for updates' : v.checkedAt ? 'Up to date' : 'Not checked yet'}
        <span className="text-lead font-normal text-fg-muted">· {v.current}</span>
      </>
    )
    detail = checkError ?? (v.checkedAt ? `Checked ${relativeTime(v.checkedAt)}.` : 'The first check runs a minute after the server starts.')
  }
  if (!action && v.checkEnabled && !running)
    action = (
      <DoneButton
        icon={<RefreshCw className={cn('size-3.5', check.isPending && 'animate-spin')} />}
        done={checked}
        doneLabel="Checked"
        disabled={check.isPending}
        onClick={() => check.mutate()}
      >
        {check.isPending ? 'Checking…' : 'Check Now'}
      </DoneButton>
    )

  return (
    <div className="flex items-start gap-4" aria-live="polite">
      <div className="min-w-0 flex-1">
        <p className="flex items-center gap-2.5 text-title font-semibold tracking-[-0.01em]">
          <span aria-hidden className={cn('size-2.5 shrink-0 rounded-full', dot[tone], running && 'animate-shimmer')} />
          <span className="flex min-w-0 items-baseline gap-2">{line}</span>
        </p>
        <p className="mt-1.5 pl-5 text-body text-fg-muted">{detail}</p>
      </div>
      {action && <div className="shrink-0">{action}</div>}
      <ConfirmDialog
        open={confirm}
        onOpenChange={(o) => {
          if (!o) {
            setConfirm(false)
            setId(noIdentity)
            start.reset()
          }
        }}
        title={`Upgrade to ${v.latest?.version}?`}
        description={upgradeScope((u?.nodes ?? []).filter((n) => !n.controlPlane).length)}
        confirmLabel="Upgrade"
        loading={start.isPending}
        onConfirm={() => start.mutate()}
      >
        <Identity value={id} onChange={setId} />
        {start.error && <p className="mt-2 text-center text-caption text-danger">{errorMessage(start.error)}</p>}
      </ConfirmDialog>
    </div>
  )
}

/** What one upgrade moves: Servera, then each other server. */
function upgradeScope(others: number) {
  const them = others === 0 ? 'Servera moves' : `Servera, then its ${others === 1 ? 'other server' : `${others} other servers`}, move`
  return `${them} to it, with a backup first. Apps keep running.`
}

/** The version this page's dashboard was loaded with; another one answering means it was upgraded. */
let loadedVersion: string | undefined

/** Whether an upgrade is under way: Servera's own, or the other servers' after it (ADR 0070). */
function underWay(u: UpgradeInfo | undefined) {
  if (!u) return false
  return (u.status?.state === 'running' && !u.stale) || u.nodesRunning || u.plan?.phase === 'servera' || u.plan?.phase === 'servers'
}

/** A release's notes under its version, with a link to its page. */
function ReleaseNotes({ release, info }: { release: Release; info: string }) {
  return (
    <Section
      title={`What’s new in ${release.version}`}
      info={info}
      action={
        <a
          href={release.url}
          target="_blank"
          rel="noreferrer noopener"
          className="inline-flex items-center gap-1 text-caption font-medium text-fg-muted hover:text-fg"
        >
          Release page
          <ExternalLink className="size-3" />
        </a>
      }
    >
      <Notes text={release.notes} />
    </Section>
  )
}

/** The release notes, folded to their first part until asked for when they are long. */
function Notes({ text }: { text: string }) {
  const [all, setAll] = useState(false)
  const [long, setLong] = useState(false)
  const body = useRef<HTMLDivElement>(null)
  useLayoutEffect(() => {
    if (body.current) setLong(body.current.scrollHeight > NOTES_FOLD + 40)
  }, [text])
  if (!text.trim()) return <p className="text-body text-fg-muted">No notes for this release.</p>
  const folded = long && !all
  return (
    <div>
      <div ref={body} className="relative overflow-hidden" style={folded ? { maxHeight: NOTES_FOLD } : undefined}>
        <Markdown text={text} />
        {folded && <div aria-hidden className="pointer-events-none absolute inset-x-0 bottom-0 h-20 bg-gradient-to-t from-bg to-transparent" />}
      </div>
      {long && (
        <button type="button" onClick={() => setAll((a) => !a)} className="mt-2 text-caption font-medium text-fg-muted hover:text-fg">
          {all ? 'Show less' : 'Show all notes'}
        </button>
      )}
    </div>
  )
}

const NOTES_FOLD = 260

/** Every server's agent version; the ones behind the control plane can be upgraded one at a time. */
function Servers({ v, u }: { v: VersionInfo; u: UpgradeInfo }) {
  const qc = useQueryClient()
  const [confirm, setConfirm] = useState(false)
  const [id, setId] = useState(noIdentity)
  const upgrade = useMutation({
    mutationFn: () => api.upgradeNodes(id.password, id.code),
    // The dialog shows a failure itself.
    meta: { silent: true },
    onSuccess: () => {
      setConfirm(false)
      setId(noIdentity)
      void qc.invalidateQueries({ queryKey: keys.upgrade })
    },
  })
  const behind = u.nodes.filter((n) => !n.controlPlane && !same(n.version, v.current))
  const nodes = [...u.nodes].sort((a, b) => Number(b.controlPlane) - Number(a.controlPlane))

  return (
    <Section
      title="Servers"
      info="Each server runs an agent; it should run the same version as Servera. Servers are upgraded one at a time, each going back on its own if its new agent does not connect."
      action={
        u.nodesRunning ? (
          <span className="text-caption text-fg-muted">Upgrading {u.nodesCurrent}…</span>
        ) : (
          behind.length > 0 &&
          !v.updateAvailable &&
          isRelease(v.current) && (
            <Button size="sm" onClick={() => setConfirm(true)}>
              Upgrade {behind.length === 1 ? 'Server' : `${behind.length} Servers`}
            </Button>
          )
        )
      }
    >
      <ul className={listClass}>
        {nodes.map((n) => {
          const failed = u.nodesDone.find((o) => o.node === n.name && !o.ok)
          const working = u.nodesRunning && u.nodesCurrent === n.name
          const [label, tone] = working
            ? ['Upgrading…', 'bg-change animate-shimmer']
            : failed
              ? [failed.detail || 'Upgrade failed', 'bg-danger']
              : !n.online
                ? ['Offline', 'bg-fg-subtle']
                : n.controlPlane || same(n.version, v.current)
                  ? ['Up to date', 'bg-success']
                  : ['Older agent', 'bg-warning']
          return (
            <li key={n.name} className="flex items-center gap-3 px-3 py-3 text-body transition-colors hover:bg-surface-2/60">
              <span className="min-w-0 flex-1 truncate font-medium">
                {n.name}
                {n.controlPlane && <span className="ml-2 hidden text-caption font-normal text-fg-subtle sm:inline">runs Servera</span>}
              </span>
              <span className="w-20 shrink-0 truncate font-mono text-caption text-fg-muted sm:w-40">{n.version || 'unknown'}</span>
              <span className="flex max-w-32 shrink-0 items-center justify-end gap-2 text-caption text-fg-muted sm:w-44 sm:max-w-none">
                <span className="truncate">{label}</span>
                <span aria-hidden className={cn('size-2 shrink-0 rounded-full', tone)} />
              </span>
            </li>
          )
        })}
      </ul>
      <ConfirmDialog
        open={confirm}
        onOpenChange={(o) => {
          if (!o) {
            setConfirm(false)
            setId(noIdentity)
            upgrade.reset()
          }
        }}
        title={`Upgrade the servers to ${v.current}?`}
        description="Each server restarts its agent on the new version; its apps keep running."
        confirmLabel="Upgrade Servers"
        loading={upgrade.isPending}
        onConfirm={() => upgrade.mutate()}
      >
        <Identity value={id} onChange={setId} />
        {upgrade.error && <p className="mt-2 text-center text-caption text-danger">{errorMessage(upgrade.error)}</p>}
      </ConfirmDialog>
    </Section>
  )
}

/** How the last upgrade went, with its log. */
function LastUpgrade({ u, current }: { u: UpgradeInfo; current: string }) {
  const st = u.status!
  const bad = u.stale || st.state === 'failed' || st.state === 'rolled-back'
  const [open, setOpen] = useState(bad)
  const [label, tone] = u.stale || st.state === 'failed' ? ['Did not finish', 'bg-danger'] : st.state === 'rolled-back' ? ['Went back', 'bg-warning'] : ['Succeeded', 'bg-success']
  return (
    <Section title="Last upgrade" info="The database backup taken before each upgrade is kept on the server that runs Servera.">
      <div className="-mx-3 flex flex-wrap items-center gap-3 px-3 py-3 text-body">
        <span className="min-w-0 flex-1 basis-40 truncate">
          <span className="font-mono">{st.from || '…'}</span>
          <span className="text-fg-subtle"> → </span>
          <span className="font-mono">{st.version}</span>
          {st.state === 'rolled-back' && <span className="text-fg-muted">, back on {st.from || current}</span>}
        </span>
        <time dateTime={st.updatedAt} title={absoluteTime(st.updatedAt)} className="shrink-0 text-caption text-fg-muted">
          {relativeTime(st.updatedAt)}
        </time>
        <span className="flex shrink-0 items-center justify-end gap-2 text-caption text-fg-muted sm:w-32">
          {label}
          <span aria-hidden className={cn('size-2 rounded-full', tone)} />
        </span>
        {st.log.trim() && (
          <Button size="sm" variant="ghost" onClick={() => setOpen((o) => !o)}>
            {open ? 'Hide Log' : 'Log'}
          </Button>
        )}
      </div>
      {open && st.log.trim() && <LogText text={st.log} />}
    </Section>
  )
}

function LogSection({ log }: { log: string }) {
  if (!log.trim()) return null
  return (
    <Section title="Log" info="What the upgrader has done so far, as it writes it.">
      <LogText text={log} />
    </Section>
  )
}

function LogText({ text }: { text: string }) {
  return (
    <pre className="max-h-[320px] overflow-auto rounded-card bg-surface-2 px-4 py-3 font-mono text-micro leading-relaxed whitespace-pre-wrap text-fg-muted">
      {text}
    </pre>
  )
}

/** The same upgrade from the server's terminal, for when the button cannot run it. */
function Terminal({ v, others }: { v: VersionInfo; others: number }) {
  return (
    <Section
      title="From a terminal"
      info={`The same upgrade the button runs, on the server that runs Servera. It backs up Servera’s database first, keeps apps running, and goes back to ${v.current} on its own if the new version does not start.`}
    >
      <CodeBlock title="Server that runs Servera" code={v.command!} />
      {others > 0 && (
        <CodeBlock
          title={others === 1 ? 'Then on the other server' : `Then on each of the other ${others} servers`}
          code={`sudo /opt/servera/upgrade.sh --agent-only --version ${v.latest!.version}`}
        />
      )}
    </Section>
  )
}

