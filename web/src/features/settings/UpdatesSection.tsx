import { FileText, History, RefreshCw, SquareTerminal } from 'lucide-react'
import { LeaveIcon } from '@/components/ui/acts'
import { useState } from 'react'
import { Group, Groups, Row } from '@/components/Pane'
import { Button } from '@/components/ui/Button'
import { PageError } from '@/components/ui/EmptyState'
import { MenuItem } from '@/components/ui/Menu'
import { api } from '@/lib/api'
import { pluralize, stopwatch } from '@/lib/format'
import { newsOf } from '@/lib/releaseNotes'
import { sentence } from '@/lib/sentence'
import type { UpgradeInfo, VersionInfo } from '@/lib/types'
import { autoRow, isRelease, laggingWhy, phaseOf, plain, serversOf, standing, unreachableWhy, type AutoRow, type Standing } from '@/lib/upgrade'
import { useNow } from '@/lib/useNow'
import { NameLine } from './NameLine'
import { AutoUpdateDialog, Commands, LastUpgradeDialog, NewsDialog, TerminalDialog, UpgradeQuestion } from './updates/dialogs'
import { Head, Waiting, type Says } from './updates/Head'
import { LogGroup } from './updates/Log'
import { News } from './updates/News'
import { ServerSteps, UpgradeSteps } from './updates/Steps'
import { useUpgrade } from './updates/useUpgrade'

type Asks = 'upgrade' | 'servers' | 'news' | 'terminal' | 'last' | 'auto'

/**
 * Settings, Updates: which version runs and, when there is something to do about it, the one thing
 * to do. Upgrading (ADR 0022, ADR 0070) shows its steps, waits while Servera restarts, and goes on
 * in the new version's own dashboard.
 */
export function UpdatesSection() {
  const { v, u, error, retry, away, greets, check, checking, follow } = useUpgrade()
  const [asks, setAsks] = useState<Asks | null>(null)
  if (!v || !u) return error ? <PageError error={error} onRetry={retry} /> : <Waiting />

  const at = standing(v, u)
  const others = u.nodes.filter((n) => !n.controlPlane).length
  const release = isRelease(v.current)
  // Servera cannot move itself to the release: what to do instead is on the page.
  const byHand = at.is === 'new' && !u.available
  const behind = v.behind.length > 0 ? v.behind : v.latest ? [v.latest] : []
  const menu = release
    ? [
        (at.is === 'failed' || (at.is !== 'new' && v.installed && !greets)) && (
          <MenuItem key="news" icon={<FileText />} onSelect={() => setAsks('news')}>
            What’s New
          </MenuItem>
        ),
        at.is === 'new' && (
          <MenuItem key="github" icon={<LeaveIcon />} onSelect={() => window.open(at.release.url, '_blank', 'noopener')}>
            Open on GitHub
          </MenuItem>
        ),
        v.checkEnabled && at.is !== 'unreachable' && (
          <MenuItem key="check" icon={<RefreshCw />} onSelect={() => check.mutate('hand')}>
            Check Now
          </MenuItem>
        ),
        ((v.updateAvailable && !byHand) || at.is === 'behind') && (
          <MenuItem key="terminal" icon={<SquareTerminal />} onSelect={() => setAsks('terminal')}>
            Upgrade from a Terminal…
          </MenuItem>
        ),
        at.is !== 'failed' && u.status && (
          <MenuItem key="last" icon={<History />} onSelect={() => setAsks('last')}>
            Last Upgrade…
          </MenuItem>
        ),
      ].filter(Boolean)
    : []
  const dialog = (which: Asks) => ({ open: asks === which, onOpenChange: (open: boolean) => setAsks(open ? which : null) })

  return (
    <Groups>
      <Head
        says={checking ? { mark: 'neutral', busy: true, title: 'Checking for updates', aside: plain(v.current) } : saysOf(at, v, u, { away, greets })}
        action={
          at.is === 'new' && u.available ? (
            <Button variant="primary" onClick={() => setAsks('upgrade')}>
              Upgrade
            </Button>
          ) : at.is === 'failed' && u.available ? (
            <Button variant="primary" onClick={() => setAsks('upgrade')}>
              Try Again
            </Button>
          ) : at.is === 'behind' && at.servers.some((n) => n.online) ? (
            <Button variant="primary" onClick={() => setAsks('servers')}>
              Upgrade {at.servers.length === 1 ? 'Server' : 'Servers'}
            </Button>
          ) : at.is === 'unreachable' ? (
            <Button loading={checking} onClick={() => check.mutate('hand')}>
              Try Again
            </Button>
          ) : null
        }
        menu={menu.length > 0 && at.is !== 'upgrading' ? menu : undefined}
      />

      {/* A server alone is in the head already. */}
      {at.is === 'upgrading' && (at.serversOnly ? serversOf(v, u).length > 1 && <ServerSteps v={v} u={u} /> : <UpgradeSteps u={u} phase={phaseOf(u, away, at.to)} others={others} />)}
      {(at.is === 'failed' || (at.is === 'upgrading' && !at.serversOnly)) && <LogGroup text={at.is === 'failed' ? at.log : u.status?.log} />}
      {at.is === 'behind' && at.servers.length > 1 && (
        <Group>
          {at.servers.map((n) => {
            const why = laggingWhy(u, n.name)
            return <Row key={n.name} title={n.name} value={`${plain(n.version)} → ${plain(v.current)}`} note={n.online ? why : 'Offline'} tone={n.online && why ? 'danger' : undefined} />
          })}
        </Group>
      )}
      {byHand && <Commands v={v} own others={others} />}
      {at.is === 'new' && <News releases={behind} />}
      {at.is === 'current' && greets && v.installed && <News releases={[v.installed]} before={false} />}

      {release && at.is !== 'upgrading' && (v.checkEnabled || u.auto) && (
        <Group>
          <AutoUpdates {...autoRow(v, u)} onPress={() => setAsks('auto')} />
        </Group>
      )}

      {v.latest && (
        <UpgradeQuestion
          {...dialog('upgrade')}
          title={`Upgrade to ${plain(v.latest.version)}?`}
          description={scopeOf(others, u.runningDeploys)}
          label="Upgrade"
          run={(password, code) => api.startUpgrade(v.latest!.version, password, code).then(follow)}
        />
      )}
      <UpgradeQuestion
        {...dialog('servers')}
        title={at.is === 'behind' && at.servers.length === 1 ? `Upgrade ${at.servers[0].name} to ${plain(v.current)}?` : `Upgrade the servers to ${plain(v.current)}?`}
        description="Apps keep running."
        label="Upgrade"
        run={(password, code) => api.upgradeNodes(password, code).then(follow)}
      />
      <NewsDialog {...dialog('news')} version={at.is === 'failed' ? at.to : v.current} releases={at.is === 'failed' ? behind : v.installed ? [v.installed] : []} />
      <TerminalDialog {...dialog('terminal')} v={v} own={at.is !== 'behind'} others={others} />
      <LastUpgradeDialog {...dialog('last')} u={u} />
      <AutoUpdateDialog {...dialog('auto')} v={v} u={u} />
    </Groups>
  )
}

const AutoUpdates = ({ value, hours, note, tone, onPress }: AutoRow & { onPress: () => void }) => (
  <Row
    title={
      <NameLine
        name="Update automatically"
        value={
          <>
            {value}
            {hours && <span className="max-sm:hidden">{hours}</span>}
          </>
        }
      />
    }
    note={note}
    tone={tone}
    onPress={onPress}
  />
)

/** The head's words for each standing. */
function saysOf(at: Standing, v: VersionInfo, u: UpgradeInfo, { away, greets }: { away: boolean; greets?: boolean }): Says {
  const version = plain(v.current)
  switch (at.is) {
    case 'upgrading': {
      const servers = at.serversOnly ? serversOf(v, u) : []
      return {
        mark: 'warning',
        busy: true,
        title: at.serversOnly ? `Upgrading ${servers.length === 1 ? servers[0] : 'the servers'}` : `Upgrading to ${plain(at.to)}`,
        aside: at.serversOnly ? undefined : <Running since={u.plan?.startedAt ?? u.status?.startedAt} />,
        why: away ? 'Servera is restarting. This page comes back by itself.' : 'Apps keep running, and you can leave this page.',
      }
    }
    case 'failed':
      return { mark: 'danger', title: `The upgrade to ${plain(at.to)} failed`, aside: `still on ${version}`, why: at.why }
    case 'new':
      return { mark: v.mustUpdate ? 'warning' : 'success', title: `${plain(at.release.version)} is available`, aside: `you run ${version}`, why: u.available ? (v.mustUpdate ? urgency(v) : undefined) : sentence(u.reason ?? '') }
    case 'behind': {
      const [n] = at.servers
      const why = at.servers.map((x) => (x.online ? laggingWhy(u, x.name) : '')).find(Boolean)
      const mark = why ? 'danger' : 'warning'
      return at.servers.length > 1
        ? { mark, title: `${at.servers.length} servers run an older Servera` }
        : { mark, title: `${n.name} runs an older Servera`, aside: `${plain(n.version)} → ${version}`, why: n.online ? why : 'It is offline. Upgrade it once it is back.' }
    }
    case 'source':
      return { mark: 'neutral', title: 'Development build', aside: version === 'dev' ? undefined : version }
    case 'off':
      return { mark: 'neutral', title: 'Checks for updates are off', aside: version, why: 'SERVERA_UPDATE_CHECK is off on the server.' }
    case 'unreachable':
      return { mark: 'neutral', title: 'Could not check for updates', aside: version, why: unreachableWhy(at.why) }
    case 'unchecked':
      return { mark: 'neutral', title: 'Not checked yet', aside: version }
    case 'current':
      return greets ? { mark: 'done', title: `Servera is on ${version}` } : { mark: 'success', title: 'Up to date', aside: version }
  }
}

/** Why this one should not wait (ADR 0069). */
function urgency(v: VersionInfo): string {
  const fixes = newsOf(v.behind).items.filter((n) => n.security).length
  if (fixes > 0) return fixes === 1 ? 'It fixes a security issue.' : `It fixes ${fixes} security issues.`
  return `You are ${pluralize(v.behind.length, 'release')} behind.`
}

/** What one upgrade moves, and what it interrupts. */
function scopeOf(others: number, deploys: number): string {
  const then = others === 0 ? '' : others === 1 ? ' The other server follows.' : ` The ${others} other servers follow.`
  const now = deploys === 0 ? 'Apps keep running.' : `Apps keep running, and ${deploys === 1 ? 'the deploy' : `the ${deploys} deploys`} under way now ${deploys === 1 ? 'starts' : 'start'} over.`
  return `Servera backs up its database, then restarts on it.${then} ${now}`
}

function Running({ since }: { since?: string }) {
  const now = useNow(1000)
  return since ? stopwatch(now - Date.parse(since)) : null
}
