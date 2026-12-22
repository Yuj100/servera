import { describe, expect, it } from 'vitest'
import { dayTime } from '@/lib/format'
import type { ProjectPreviews, PullRequestPreview, SeedState } from '@/lib/types'
import { askLine, everyMinutes, factsOf, inOrder, limitChoices, list, missingFor, missingLine, seedProblem, sleepChoices, stateWord, tellsGitHub, viewLabel, withoutApp } from './previews'

const GITLAB = 'https://gitlab.example.com/acme/billing'
const previews = (o: Partial<ProjectPreviews> = {}): ProjectPreviews => ({
  apps: [{ id: 'web', name: 'web', source: 'repo', repo: 'acme/shop' }, { id: 'api', name: 'api', source: 'image' }],
  databases: [],
  github: { app: true, token: true, webhooks: true },
  previews: [],
  repos: ['acme/shop'],
  settings: { enabled: false },
  unread: [],
  ...o,
})
const pr = (o: Partial<PullRequestPreview>): PullRequestPreview => ({
  id: String(o.number),
  number: 1,
  repo: 'acme/shop',
  title: '',
  url: '',
  author: 'grace',
  headRef: '',
  headSha: '',
  baseRef: 'main',
  state: 'active',
  updatedAt: '',
  ...o,
})
const seed = (o: Partial<SeedState>): SeedState => ({ serviceId: '', serviceName: 'postgres', backupId: '', backupCreatedAt: '', state: 'done', ...o })

describe('what previews need', () => {
  const none = { app: false, token: false, webhooks: false }
  it('asks for the source before the repository', () => {
    expect(missingFor(previews({ github: none, repos: [], apps: [] }), { configured: false })).toEqual({ what: 'source', repos: [] })
    expect(missingFor(previews({ repos: [] }), { configured: true })).toEqual({ what: 'repository', services: [{ id: 'api', name: 'api', source: 'image' }] })
    expect(missingFor(previews(), { configured: true })).toBeUndefined()
  })
  it('counts any way to read them: the App, a token, a connection', () => {
    expect(missingFor(previews({ github: none }), { configured: false, staticToken: true })).toBeUndefined()
    expect(missingFor(previews({ repos: [GITLAB] }), undefined)).toBeUndefined()
  })
  it('stands in the way only when no repository can be read', () => {
    expect(missingFor(previews({ repos: ['acme/shop', GITLAB], unread: [GITLAB] }), { configured: true })).toBeUndefined()
    const m = missingFor(previews({ repos: [GITLAB], unread: [GITLAB] }), { configured: true })
    expect(m && missingLine(m)).toBe('Servera cannot read gitlab.example.com/acme/billing yet')
  })
})

it('tells GitHub of builds from there, once it is let in', () => {
  const none = { app: false, token: false, webhooks: false }
  expect(tellsGitHub(previews(), { configured: true })).toBe(true)
  expect(tellsGitHub(previews({ github: none }), { configured: false })).toBe(false)
  expect(tellsGitHub(previews({ repos: [GITLAB] }), { configured: true })).toBe(false)
})

it('finds the GitHub accounts without the App, whatever their case', () => {
  const github = { configured: true, installations: [{ account: 'Acme' }] } as Parameters<typeof withoutApp>[1]
  expect(withoutApp(['acme/shop', 'other/site', 'other/api', GITLAB], github)).toEqual(['other'])
  expect(withoutApp(['other/site'], { configured: false })).toEqual([])
})

it('looks at GitHub every five minutes only without a way in', () => {
  const github = { app: true, token: false, webhooks: true }
  expect(everyMinutes({ repos: ['acme/shop'], github })).toBe(5)
  expect(everyMinutes({ repos: ['acme/shop'], github: { ...github, token: true } })).toBe(1)
  expect(everyMinutes({ repos: [GITLAB], github })).toBe(1)
})

it('puts those that wait for a person first', () => {
  const rows = inOrder([pr({ number: 1, state: 'dismissed' }), pr({ number: 2, state: 'waiting' }), pr({ number: 3 }), pr({ number: 9 }), pr({ number: 4, state: 'approval' }), pr({ number: 5, state: 'fork' })])
  expect(rows.map((p) => p.number)).toEqual([5, 4, 9, 3, 2, 1])
})

describe('what a preview says', () => {
  it('has a word only when it is not simply there', () => {
    expect(stateWord(pr({}))).toBeUndefined()
    expect(stateWord(pr({ state: 'waiting' }))).toBe('Waiting for a slot')
    expect(stateWord(pr({ seeds: [seed({ state: 'pending' })] }))).toBe('Restoring data…')
  })
  it('says whose fork waits', () => {
    expect(askLine(pr({ state: 'fork' }))).toBe("From grace's fork")
    expect(askLine(pr({ state: 'approval', author: '' }))).toBe('New commit from a fork')
    expect(askLine(pr({}))).toBeUndefined()
  })
  it('names the databases that started without their backup', () => {
    expect(seedProblem([seed({})])).toBeUndefined()
    expect(seedProblem([seed({ state: 'failed', detail: 'The chosen backup no longer exists.' })])).toBe('postgres started without its backup. The chosen backup no longer exists.')
    expect(seedProblem([seed({ state: 'failed' }), seed({ state: 'failed', serviceName: 'mysql' })])).toBe('postgres and mysql started without their backups.')
  })
  it('has its branches, whose it is, and the data it started with in its menu', () => {
    const now = Date.parse('2026-12-22T12:00:00Z')
    const p = pr({ headRef: 'guest-checkout', baseRef: 'main', author: 'ada', updatedAt: '2026-12-22T10:00:00Z' })
    expect(factsOf(p, now)).toEqual(['guest-checkout → main', 'ada · 2 hr ago'])
    expect(factsOf({ ...p, author: '' }, now)[1]).toBe('2 hr ago')
    const taken = '2026-12-19T14:00:00Z'
    expect(factsOf({ ...p, seeds: [seed({ backupCreatedAt: taken }), seed({ state: 'failed', serviceName: 'mysql' })] }, now).slice(2)).toEqual([`Data in postgres: ${dayTime(taken)}`])
  })
  it('is read where it was opened', () => {
    expect(viewLabel('acme/shop')).toBe('View on GitHub')
    expect(viewLabel(GITLAB)).toBe('View on GitLab')
    expect(viewLabel('https://code.example.com/acme/shop')).toBe('View Request')
  })
})

describe('choices', () => {
  it('keeps a value that was set elsewhere', () => {
    expect(sleepChoices(0).map(([, l]) => l)).toEqual(['15 minutes', '30 minutes', '1 hour', '4 hours', 'Never'])
    expect(sleepChoices(90).map(([m]) => m)).toEqual([15, 0, 60, 90, 240, -1])
    expect(sleepChoices(-1)).toHaveLength(5)
    expect(limitChoices(5)).toEqual([1, 2, 3, 5, 10, 20])
    expect(limitChoices(7)).toEqual([1, 2, 3, 5, 7, 10, 20])
  })
  it('lists names as one reads them', () => {
    expect([list([]), list(['a']), list(['a', 'b']), list(['a', 'b', 'c'])]).toEqual(['', 'a', 'a and b', 'a, b and c'])
  })
})
