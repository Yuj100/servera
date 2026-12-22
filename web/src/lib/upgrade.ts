import type { Release, UpgradeInfo, UpgradeNode, UpgradePlan, VersionInfo } from './types'
import { duration, plainError, relativeTime } from './format'
import { sentence } from './sentence'
import { nextWindow } from './updateWindow'

/** Versions are said without the "v" of their tag: "0.2.0". */
export const plain = (version = '') => version.replace(/^v/, '')

export const same = (a = '', b = '') => plain(a) === plain(b)

/** A build that has releases to compare itself with; one from source is named by its commit. */
export const isRelease = (version: string) => /^v?\d+\.\d+\.\d+(-[0-9A-Za-z.-]+)?$/.test(version)

/** "0.1" of "v0.1.3": what automatic updates stay within (ADR 0104). */
export const series = (version: string) => plain(version).split('.').slice(0, 2).join('.')

/** The steps of an upgrade, in order (ADR 0070). */
export type Phase = 'download' | 'backup' | 'restart' | 'servers'

/** Which step the upgrade is on, from the upgrader's own step line and the servers' progress. */
export function phaseOf(u: UpgradeInfo | undefined, restarting: boolean, target: string): Phase {
  const st = u?.status
  if (u?.nodesRunning || u?.plan?.phase === 'servers') return 'servers'
  if (st?.state === 'succeeded' && same(st.version, target)) return 'servers'
  if (restarting) return 'restart'
  const step = st && !(u?.plan && isOld(st, u.plan)) ? st.step : ''
  if (/^backing up/i.test(step)) return 'backup'
  if (/^(switching|starting servera|waiting|checking)|healthy/i.test(step)) return 'restart'
  return 'download'
}

/** Where an installation stands: the one thing Updates says. */
export type Standing =
  | { is: 'upgrading'; to: string; serversOnly: boolean }
  | { is: 'failed'; to: string; why: string; log: string }
  | { is: 'new'; release: Release }
  /** Servera is current and these servers are not. */
  | { is: 'behind'; servers: UpgradeNode[] }
  | { is: 'source' }
  | { is: 'off' }
  | { is: 'unchecked' }
  | { is: 'unreachable'; why: string }
  | { is: 'current' }

/**
 * What stands above everything else, first: an upgrade under way, one that failed, a newer release,
 * servers left behind, and why nobody can say whether there is a newer release.
 */
export function standing(v: VersionInfo, u: UpgradeInfo, now = Date.now()): Standing {
  const failed = failureOf(v, u, now)
  if (!failed && underWay(u)) {
    // The servers' own upgrade has no part of Servera's in it.
    const serversOnly = u.nodesRunning && !(u.plan?.phase === 'servera' || u.plan?.phase === 'servers')
    return { is: 'upgrading', to: serversOnly ? v.current : (u.plan?.version ?? u.status?.version ?? v.current), serversOnly }
  }
  // One that failed is said for as long as it is the newest there is to go to.
  if (failed && (!v.updateAvailable || !v.latest || same(v.latest.version, failed.to))) return failed
  if (v.updateAvailable && v.latest) return { is: 'new', release: v.latest }
  const servers = lagging(v, u)
  if (servers.length > 0) return { is: 'behind', servers }
  if (!isRelease(v.current)) return { is: 'source' }
  if (!v.checkEnabled) return { is: 'off' }
  if (v.checkError) return { is: 'unreachable', why: v.checkError }
  return v.checkedAt ? { is: 'current' } : { is: 'unchecked' }
}

/** The servers whose agent is of another version than Servera. One that never connected has none. */
export function lagging(v: VersionInfo, u: UpgradeInfo): UpgradeNode[] {
  return isRelease(v.current) ? u.nodes.filter((n) => !n.controlPlane && n.version && !same(n.version, v.current)) : []
}

/** The servers that an upgrade of theirs alone is about: the ones it has been to and the ones still to come. */
export function serversOf(v: VersionInfo, u: UpgradeInfo): string[] {
  return [...new Set([...u.nodesDone.map((n) => n.node), ...lagging(v, u).map((n) => n.name)])]
}

/** Whether an upgrade is under way: Servera's own, or the other servers' after it (ADR 0070). */
export function underWay(u: UpgradeInfo | undefined): boolean {
  if (!u) return false
  return (u.status?.state === 'running' && !u.stale) || u.nodesRunning || u.plan?.phase === 'servera' || u.plan?.phase === 'servers'
}

/** How long a started upgrade may be without any word of it: its first step can pull an image for minutes. */
const SILENT = 30 * 60_000

/** The last upgrade's failure, while the installation still runs what it ran before it. */
function failureOf(v: VersionInfo, u: UpgradeInfo, now: number): Extract<Standing, { is: 'failed' }> | null {
  const { status, plan } = u
  const st = status && !(plan && isOld(status, plan)) ? status : undefined
  const to = st?.version ?? plan?.version
  if (!to || same(to, v.current)) return null
  const failed = (why: string) => ({ is: 'failed' as const, to, why: why || QUIET, log: st?.log ?? '' })
  if (st && u.stale) return failed(QUIET)
  if (st?.state === 'rolled-back') return failed(`It did not start, so Servera went back to ${plain(v.current)} by itself. Nothing is lost.`)
  if (st?.state === 'failed') return failed(reasonOf(st.detail || st.step))
  if (st?.state === 'running') return null
  if (plan?.phase === 'failed') return failed(reasonOf(plan.detail ?? ''))
  if (plan?.phase === 'servera' && now - Date.parse(plan.startedAt) > SILENT) return failed(QUIET)
  return null
}

const QUIET = 'It stopped without saying why.'

/** What stopped an upgrade, in words: the upgrader's own line names images and files (scripts/upgrade.sh). */
export function reasonOf(detail: string): string {
  if (/cannot pull|pull the upgrader/i.test(detail)) return 'The new version could not be downloaded. Check that the server reaches the registry and has room on its disk.'
  if (/backup (failed|is empty|is not readable)/i.test(detail)) return 'The backup before it failed, so nothing was changed.'
  if (/rolled back|went back/i.test(detail)) return 'The new version did not start, so it went back.'
  if (/is offline/i.test(detail)) return 'It was offline.'
  if (/cannot (run the upgrader|update itself)/i.test(detail)) return 'Its agent is too old to update itself.'
  if (/did not come back/i.test(detail)) return 'It did not come back within 15 minutes.'
  const text = plainError(detail, 240).trim()
  return text && `${sentence(text)}${/[.!?…]$/.test(text) ? '' : '.'}`
}

/** Why a server stayed behind, when it was tried. */
export function laggingWhy(u: UpgradeInfo, name: string): string {
  const now = u.nodesDone.find((n) => n.node === name && !n.ok)?.detail
  const then = u.plan?.phase === 'failed' && u.plan.detail?.startsWith(`${name}: `) ? u.plan.detail.slice(name.length + 2) : ''
  return reasonOf(now ?? then ?? '')
}

/** The servers that were tried and did not follow, while the upgrade goes on: one that was only offline is taken on later. */
export function leftBehind(u: UpgradeInfo): { why: string; tone: 'warning' | 'danger' } | undefined {
  const left = u.nodesDone.filter((n) => !n.ok)
  if (left.length === 0) return undefined
  const sentences = left.map(({ node }) => {
    const why = laggingWhy(u, node) || 'It failed.'
    return why.startsWith('It ') ? `${node}${why.slice(2)}` : `${node}: ${why}`
  })
  return { why: sentences.join(' '), tone: left.every((n) => /is offline/i.test(n.detail ?? '')) ? 'warning' : 'danger' }
}

/** What the upgrader last reported can be about the try before this one. Its times are whole seconds. */
const isOld = (st: NonNullable<UpgradeInfo['status']>, plan: UpgradePlan) => Date.parse(st.updatedAt) < Date.parse(plan.startedAt) - 2000

/** Whether the page has an upgrade to greet: one that ended in the last half hour, on every server, and was not seen yet. */
export function justUpgraded(v: VersionInfo, u: UpgradeInfo, now = Date.now()): boolean {
  if (same(v.notice.seen, v.current)) return false
  const recent = (at?: string) => !!at && now - Date.parse(at) < 30 * 60_000
  if (u.plan && same(u.plan.version, v.current)) return u.plan.phase === 'done' && recent(u.plan.finishedAt)
  // Upgraded another way: from a terminal, or by an earlier dashboard.
  return recent(v.upgradedAt) && u.status?.state === 'succeeded' && same(u.status.version, v.current)
}

/** How often a tab may load the dashboard of another version, and in what time. */
const RELOADS = 3
const WITHIN = 10 * 60_000

/** The times this tab did so, this one among them, or null when it is too often: two versions that answer in turn would reload it for ever. */
export function reloads(stored: string | null, now = Date.now()): number[] | null {
  const lately = (stored ?? '').split(',').map(Number).filter((t) => t > now - WITHIN)
  return lately.length < RELOADS ? [...lately, now] : null
}

/** The last upgrade in a sentence or two: from where to where, when, and how it ended. */
export function lastUpgrade(u: UpgradeInfo, now = Date.now()): string {
  const st = u.status
  if (!st) return ''
  const plan = u.plan && same(u.plan.version, st.version) ? u.plan : undefined
  const way = `${st.from ? `From ${plain(st.from)} to` : 'To'} ${plain(st.version)}`
  const when = `${relativeTime(st.updatedAt, now)}${plan?.auto ? ', by itself' : ''}`
  if (st.state === 'succeeded') return `${way}, ${when}. It took ${duration(Date.parse(st.updatedAt) - Date.parse(st.startedAt))}.`
  const why = st.state === 'rolled-back' ? `The new version did not start, so Servera went back to ${plain(st.from)}.` : reasonOf(st.detail || st.step)
  return `${way}, ${when}. It failed. ${why}`.trim()
}

export interface AutoRow {
  /** The release it takes next and its day, beside the switch. */
  next?: string
  note?: string
  tone?: 'warning' | 'danger'
}

/** The row of updating by itself (ADR 0104): what it takes next and when, and what it leaves to a person. */
export function autoRow(v: VersionInfo, u: UpgradeInfo, now = new Date()): AutoRow {
  const { auto, plan } = u
  if (!auto) return {}
  if (!v.checkEnabled) return { note: 'It cannot, because checks for updates are off.', tone: 'warning' }
  if (auto.next) {
    const [day] = nextWindow(auto.window, now).split(' ')
    return { next: `${plain(auto.next)}, ${day === 'now' ? 'in a few minutes' : day}` }
  }
  // One that failed is the head's to say, for as long as it says it.
  if (standing(v, u, now.getTime()).is === 'failed') return {}
  if (auto.asks) return { note: `${plain(auto.asks)} waits for you: read “Before you update” first.`, tone: 'warning' }
  if (plan?.auto && plan.phase === 'failed' && !same(plan.version, v.current)) {
    return { note: `${plain(plan.version)} failed ${relativeTime(plan.finishedAt ?? plan.startedAt, now.getTime())}.`, tone: 'danger' }
  }
  return {}
}

/** Why nobody can say whether there is a newer release, from what the check ran into. */
export function unreachableWhy(error: string): string {
  const host = /https?:\/\/([^/\s":]+)/.exec(error)?.[1]
  if (/rate limit|\b(403|429)\b/i.test(error)) return `${host ?? 'GitHub'} asks to wait before the next check. Servera looks again by itself.`
  if (/no such host|dial |timeout|deadline|refused|unreachable|reset by peer|certificate|tls:|EOF/i.test(error)) return `The server cannot reach ${host ?? 'GitHub'}.`
  return reasonOf(error)
}
