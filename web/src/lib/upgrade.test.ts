import { describe, expect, test } from 'vitest'
import type { Release, UpgradeInfo, VersionInfo } from './types'
import { autoRow, justUpgraded, laggingWhy, lastUpgrade, leftBehind, phaseOf, reasonOf, reloads, series, serversOf, standing, unreachableWhy } from './upgrade'

const now = Date.parse('2026-12-16T10:05:00Z')
const at = (minutes: number) => new Date(now + minutes * 60_000).toISOString()

const v = (over: Partial<VersionInfo> = {}): VersionInfo => ({ current: 'v0.1.0', updateAvailable: false, checkEnabled: true, checkedAt: at(-30), behind: [], mustUpdate: false, notice: {}, ...over })
const u = (over: Partial<UpgradeInfo> = {}): UpgradeInfo => ({ available: false, stale: false, runningDeploys: 0, nodes: [], nodesRunning: false, nodesDone: [], ...over })
const rel = (version: string): Release => ({ version, url: '', publishedAt: at(-600), notes: '', prerelease: false })
const newer = (version = 'v0.2.0') => v({ updateAvailable: true, latest: rel(version), behind: [rel(version)] })
const node = (name: string, version: string, over = {}) => ({ name, version, online: true, controlPlane: false, canUpgrade: true, ...over })
const status = (state: string, step = '', over = {}) =>
  ({ state, step, detail: '', version: 'v0.2.0', from: 'v0.1.0', startedAt: at(-3), updatedAt: at(-2), log: 'a log', running: state === 'running', ...over }) as NonNullable<UpgradeInfo['status']>
const plan = (phase: string, over = {}) => ({ version: 'v0.2.0', from: 'v0.1.0', startedAt: at(-3), phase, ...over }) as NonNullable<UpgradeInfo['plan']>
const is = (version: VersionInfo, upgrade: UpgradeInfo) => standing(version, upgrade, now)

test('follows the upgrader through its steps', () => {
  const t = 'v0.2.0'
  expect(phaseOf(u({ status: status('running', 'Starting') }), false, t)).toBe('download')
  expect(phaseOf(u({ status: status('running', 'Pulling ghcr.io/x/servera-server@sha256:ab') }), false, t)).toBe('download')
  expect(phaseOf(u({ status: status('running', 'Backing up the control-plane database to /x') }), false, t)).toBe('backup')
  expect(phaseOf(u({ status: status('running', 'Switching to ghcr.io/x (v0.2.0)') }), false, t)).toBe('restart')
  expect(phaseOf(u({ status: status('running', 'Backing up the control-plane database to /x') }), true, t)).toBe('restart')
  expect(phaseOf(u({ status: status('succeeded', 'Now on v0.2.0') }), false, t)).toBe('servers')
  expect(phaseOf(u({ nodesRunning: true }), false, t)).toBe('servers')
  // The try before this one ended where it ended.
  expect(phaseOf(u({ status: status('failed', 'Backing up', { updatedAt: at(-20) }), plan: plan('servera') }), false, t)).toBe('download')
})

describe('what Updates says', () => {
  test('nothing newer, or nobody can say', () => {
    expect(is(v(), u())).toEqual({ is: 'current' })
    expect(is(v({ checkedAt: undefined }), u())).toEqual({ is: 'unchecked' })
    expect(is(v({ checkError: 'no such host' }), u())).toEqual({ is: 'unreachable', why: 'no such host' })
    expect(is(v({ checkEnabled: false }), u())).toEqual({ is: 'off' })
    expect(is(v({ current: '1504509', checkEnabled: false }), u({ nodes: [node('a', '1504508')] }))).toEqual({ is: 'source' })
  })

  test('a newer release, also while the last check failed or a server lags', () => {
    expect(is({ ...newer(), checkError: 'no such host' }, u({ nodes: [node('a', 'v0.0.9')] }))).toMatchObject({ is: 'new', release: { version: 'v0.2.0' } })
  })

  test('servers left behind, never the one that has not connected yet', () => {
    const nodes = [node('cp', 'v0.1.0', { controlPlane: true }), node('a', 'v0.0.9'), node('b', '0.1.0'), node('c', '')]
    expect(is(v(), u({ nodes }))).toMatchObject({ is: 'behind', servers: [{ name: 'a' }] })
  })

  test('an upgrade from the click on, before anything is known of it', () => {
    expect(is(newer(), u({ plan: plan('servera') }))).toEqual({ is: 'upgrading', to: 'v0.2.0', serversOnly: false })
    expect(is(newer(), u({ status: status('failed', '', { updatedAt: at(-20) }), plan: plan('servera') }))).toMatchObject({ is: 'upgrading' })
    expect(is(newer(), u({ status: status('running', 'Pulling'), plan: plan('servera') }))).toMatchObject({ is: 'upgrading', to: 'v0.2.0' })
  })

  test('the servers after Servera, and the servers alone', () => {
    const on = v({ current: 'v0.2.0' })
    expect(is(on, u({ plan: plan('servers'), nodesRunning: true }))).toEqual({ is: 'upgrading', to: 'v0.2.0', serversOnly: false })
    expect(is(on, u({ plan: plan('failed'), nodesRunning: true }))).toEqual({ is: 'upgrading', to: 'v0.2.0', serversOnly: true })
    expect(is(on, u({ nodesRunning: true }))).toEqual({ is: 'upgrading', to: 'v0.2.0', serversOnly: true })
  })

  test('one that failed, until a newer release is out', () => {
    const failed = u({ status: status('failed', 'The upgrade did not finish', { detail: 'database backup failed; nothing was changed' }), plan: plan('servera') })
    expect(is(newer(), failed)).toEqual({ is: 'failed', to: 'v0.2.0', why: 'The backup before it failed, so nothing was changed.', log: 'a log' })
    expect(is(newer('v0.2.1'), failed)).toMatchObject({ is: 'new' })
    expect(is(v({ current: 'v0.2.0' }), { ...failed, plan: plan('failed') })).toEqual({ is: 'current' })
    expect(is(newer(), u({ status: status('rolled-back'), plan: plan('failed') }))).toMatchObject({ is: 'failed', why: 'It did not start, so Servera went back to 0.1.0 by itself. Nothing is lost.' })
  })

  test('one that went quiet, or never began', () => {
    expect(is(newer(), u({ stale: true, status: status('running', 'Pulling'), plan: plan('servera') }))).toMatchObject({ is: 'failed' })
    expect(is(newer(), u({ plan: plan('servera', { startedAt: at(-10) }) }))).toMatchObject({ is: 'upgrading' })
    expect(is(newer(), u({ plan: plan('servera', { startedAt: at(-40) }) }))).toMatchObject({ is: 'failed' })
    expect(is(newer(), u({ plan: plan('failed', { detail: "the release's image list answered 404 Not Found" }) }))).toMatchObject({ is: 'failed', why: 'The release’s image list answered 404 Not Found.' })
  })
})

test('says in words what stopped an upgrade', () => {
  expect(reasonOf('cannot pull ghcr.io/x/servera-server@sha256:ab (for a private registry: docker login ghcr.io)')).toMatch(/^The new version could not be downloaded/)
  expect(reasonOf('Went back to v0.1.0: upgrade failed and was rolled back')).toBe('The new version did not start, so it went back.')
  expect(reasonOf('')).toBe('')
})

test('an upgrade of the servers alone is about the ones it was at and the ones to come', () => {
  const on = v({ current: 'v0.2.0' })
  const nodes = [node('cp', 'v0.2.0', { controlPlane: true }), node('a', 'v0.2.0'), node('b', 'v0.1.0'), node('c', 'v0.2.0')]
  expect(serversOf(on, u({ nodes, nodesRunning: true }))).toEqual(['b'])
  expect(serversOf(on, u({ nodes, nodesRunning: true, nodesDone: [{ node: 'a', ok: true }] }))).toEqual(['a', 'b'])
  expect(serversOf(on, u({ nodes, nodesRunning: true, nodesDone: [{ node: 'b', ok: false }] }))).toEqual(['b'])
})

test('names the reason a server stayed behind, from this run or the last', () => {
  const last = plan('failed', { detail: 'hel1-b: the server is offline' })
  expect(laggingWhy(u({ plan: last }), 'hel1-b')).toBe('It was offline.')
  expect(laggingWhy(u({ plan: last }), 'nbg1-c')).toBe('')
  expect(laggingWhy(u({ plan: last, nodesDone: [{ node: 'hel1-b', ok: false, detail: 'its agent did not come back on the new version within 15 minutes' }] }), 'hel1-b')).toBe('It did not come back within 15 minutes.')
})

test('says of a server that did not follow, while the others still go on', () => {
  const on = (...nodesDone: UpgradeInfo['nodesDone']) => leftBehind(u({ nodesRunning: true, nodesDone }))
  expect(on({ node: 'nbg1-a', ok: true })).toBeUndefined()
  expect(on({ node: 'nbg1-a', ok: true }, { node: 'hel1-b', ok: false, detail: 'the server is offline' })).toEqual({ why: 'hel1-b was offline.', tone: 'warning' })
  expect(on({ node: 'a', ok: false, detail: 'the server is offline' }, { node: 'b', ok: false, detail: 'its agent did not come back on the new version within 15 minutes' })).toEqual({
    why: 'a was offline. b did not come back within 15 minutes.',
    tone: 'danger',
  })
  expect(on({ node: 'a', ok: false, detail: 'its agent cannot update itself yet: run upgrade.sh --agent-only' })?.why).toBe('a: Its agent is too old to update itself.')
})

test('greets an upgrade once it carried every server', () => {
  const on = v({ current: 'v0.2.0' })
  const done = plan('done', { finishedAt: at(-1.8) })
  expect(justUpgraded(on, u({ plan: done }), now)).toBe(true)
  expect(justUpgraded(on, u({ plan: plan('servers') }), now)).toBe(false)
  expect(justUpgraded({ ...on, notice: { seen: 'v0.2.0' } }, u({ plan: done }), now)).toBe(false)
  expect(justUpgraded(on, u({ plan: done }), now + 3_600_000)).toBe(false)
})

test('greets an upgrade started elsewhere too', () => {
  const by = u({ status: status('succeeded', 'Now on v0.2.0') })
  expect(justUpgraded(v({ current: 'v0.2.0', upgradedAt: at(-2) }), by, now)).toBe(true)
  expect(justUpgraded(v({ current: 'v0.2.0' }), by, now)).toBe(false)
})

test('tells the last upgrade in a line', () => {
  const st = status('succeeded', 'Now on v0.2.0', { startedAt: at(-3), updatedAt: at(-1.7) })
  expect(lastUpgrade(u({ status: st }), now)).toBe('From 0.1.0 to 0.2.0, 1 min ago. It took 1 min 18 s.')
  expect(lastUpgrade(u({ status: st, plan: plan('done', { auto: true }) }), now)).toBe('From 0.1.0 to 0.2.0, 1 min ago, by itself. It took 1 min 18 s.')
  expect(lastUpgrade(u({ status: status('rolled-back') }), now)).toMatch(/It failed\. The new version did not start, so Servera went back to 0\.1\.0\.$/)
  expect(lastUpgrade(u(), now)).toBe('')
})

test('says when it updates by itself, and what it leaves to a person', () => {
  const window = { startHour: 2, endHour: 5, days: [0] }
  const tuesday = new Date('2026-12-22T12:00:00Z')
  const row = (over: Partial<UpgradeInfo>, version = v()) => autoRow(version, u(over), tuesday)
  expect(row({})).toEqual({})
  expect(row({ auto: { window } })).toEqual({})
  expect(row({ auto: { window, next: 'v0.1.1' } })).toEqual({ next: '0.1.1, Sunday' })
  expect(row({ auto: { window: { startHour: 10, endHour: 14 }, next: 'v0.1.1' } })).toEqual({ next: '0.1.1, in a few minutes' })
  expect(row({ auto: { window, asks: 'v0.1.1' } })).toMatchObject({ tone: 'warning', note: expect.stringMatching(/^0\.1\.1 waits for you/) })
  expect(row({ auto: { window } }, v({ checkEnabled: false }))).toMatchObject({ tone: 'warning' })
  const failed = plan('failed', { version: 'v0.1.1', auto: true, finishedAt: '2026-12-20T03:00:00Z' })
  expect(row({ auto: { window }, plan: failed }, newer())).toMatchObject({ tone: 'danger', note: '0.1.1 failed 2 days ago.' })
  // The head says it already, also when no newer release is known.
  expect(row({ auto: { window }, plan: failed }, newer('v0.1.1'))).toEqual({})
  expect(row({ auto: { window }, plan: failed })).toEqual({})
  expect(row({ auto: { window, asks: 'v0.1.1' }, plan: failed }, newer('v0.1.1'))).toEqual({})
})

test('says why the releases could not be looked up', () => {
  expect(unreachableWhy('Get "https://api.github.com/repos/a/b/releases?per_page=30": dial tcp: lookup api.github.com: no such host')).toBe('The server cannot reach api.github.com.')
  expect(unreachableWhy('the release feed answered 403 rate limit exceeded')).toBe('GitHub asks to wait before the next check. Servera looks again by itself.')
  expect(unreachableWhy('invalid character < looking for beginning of value')).toBe('Invalid character < looking for beginning of value.')
})

test('loads the dashboard of another version, but not for ever', () => {
  let stored: string | null = null
  const load = (minutes: number) => {
    const times = reloads(stored, now + minutes * 60_000)
    if (times) stored = times.join()
    return !!times
  }
  // Upgraded, back, and upgraded again; then two versions that answer in turn.
  expect([0, 1, 2, 3, 4].map(load)).toEqual([true, true, true, false, false])
  expect(load(11)).toBe(true)
  expect(reloads('not a time', now)).toEqual([now])
})

test('names the series automatic updates stay in', () => {
  expect([series('v0.1.0-rc.41'), series('1.12.3')]).toEqual(['0.1', '1.12'])
})
