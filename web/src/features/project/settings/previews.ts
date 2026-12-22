import { dayTime, plainError, pluralize, relativeTime } from '@/lib/format'
import { GIT_PROVIDER_NAMES, repoLabel, repoProvider } from '@/lib/github'
import type { GitHubStatus, ProjectPreviews, PullRequestPreview, SeedState } from '@/lib/types'

/** What previews cannot do without, the first thing first (ADR 0041, 0045). */
export type Missing =
  /** Nothing reads the pull requests: of these repositories, or of any. */
  | { what: 'source'; repos: string[] }
  /** No service of the base environment is built from a repository; these could be. */
  | { what: 'repository'; services: ProjectPreviews['apps'] }

type GitHub = Pick<GitHubStatus, 'configured' | 'staticToken' | 'installations'>

const onGitHub = (repo: string) => !repo.includes('://')

/** Whether there is an account that reads repositories. */
const connected = (d: ProjectPreviews, github: GitHub | undefined) => !!(github?.configured || github?.staticToken || d.github.token)

/** Whether GitHub is told of the project's builds. */
export const tellsGitHub = (d: ProjectPreviews, github: GitHub | undefined) => connected(d, github) && d.repos.some(onGitHub)

export function missingFor(d: ProjectPreviews, github: GitHub | undefined): Missing | undefined {
  const allUnread = d.repos.length > 0 && d.unread.length >= d.repos.length
  if (!connected(d, github) || allUnread) return { what: 'source', repos: d.unread }
  if (d.repos.length === 0) return { what: 'repository', services: d.apps.filter((a) => a.source !== 'repo') }
  return undefined
}

/** The same, under the row that turns previews on. */
export function missingLine(m: Missing): string {
  if (m.what === 'repository') return 'No service is built from a repository'
  return `Servera cannot read ${m.repos.length > 0 ? list(m.repos.map(repoLabel)) : 'your repositories'} yet`
}

/**
 * The GitHub accounts of the project's repositories that Servera's GitHub App is not installed on:
 * their private repositories cannot be built, and their pull requests are looked at every five minutes.
 */
export function withoutApp(repos: string[], github: GitHub | undefined): string[] {
  if (!github?.configured) return []
  const installed = new Set((github.installations ?? []).map((i) => i.account.toLowerCase()))
  return [...new Set(repos.filter(onGitHub).map((r) => r.split('/')[0]))].filter((owner) => !installed.has(owner.toLowerCase()))
}

/** How often Servera looks at the pull requests by itself. */
export const everyMinutes = (d: Pick<ProjectPreviews, 'repos' | 'github'>): 1 | 5 => (d.repos.some(onGitHub) && !d.github.token ? 5 : 1)

const PLACE: Record<PullRequestPreview['state'], number> = { fork: 0, approval: 0, active: 1, waiting: 2, dismissed: 3 }

/** Those that wait for a person first, then what runs, then what does not; the newest first in each. */
export const inOrder = (previews: PullRequestPreview[]) =>
  [...previews].sort((a, b) => PLACE[a.state] - PLACE[b.state] || b.number - a.number || a.repo.localeCompare(b.repo))

/** What a preview says beside its name. Nothing: it is there. */
export function stateWord(p: PullRequestPreview): string | undefined {
  if (p.state === 'waiting') return 'Waiting for a slot'
  if (p.state === 'dismissed') return 'Preview deleted'
  if (p.seeds?.some((s) => s.state === 'pending' || s.state === 'restoring')) return 'Restoring data…'
  return undefined
}

/** Why it waits for somebody's word (ADR 0059). */
export function askLine(p: PullRequestPreview): string | undefined {
  const fork = p.author ? `${p.author}'s fork` : 'a fork'
  if (p.state === 'fork') return `From ${fork}`
  if (p.state === 'approval') return `New commit from ${fork}`
  return undefined
}

/** The databases that did not start from the backup chosen for them, and why. */
export function seedProblem(seeds: SeedState[] | undefined): string | undefined {
  const failed = seeds?.filter((s) => s.state === 'failed') ?? []
  if (failed.length === 0) return undefined
  const why = failed.map((s) => s.detail).find(Boolean)
  return `${list(failed.map((s) => s.serviceName))} started without ${failed.length > 1 ? 'their backups' : 'its backup'}.${why ? ` ${plainError(why)}` : ''}`
}

/** What one looks up about it: its branches, whose it is and when it last changed, and the data it started with. */
export const factsOf = (p: PullRequestPreview, now = Date.now()): string[] => [
  `${p.headRef} → ${p.baseRef}`,
  [p.author, relativeTime(p.updatedAt, now)].filter(Boolean).join(' · '),
  ...(p.seeds ?? []).filter((s) => s.state === 'done').map((s) => `Data in ${s.serviceName}: ${dayTime(s.backupCreatedAt)}`),
]

/** Where a pull request is read: "View on GitHub". */
export function viewLabel(repo: string): string {
  const provider = repoProvider(repo)
  return provider === 'git' ? 'View Request' : `View on ${GIT_PROVIDER_NAMES[provider]}`
}

/** How many minutes a preview's apps stay awake without a visit (ADR 0066): 0 is the server's own, 30; -1 is for ever. */
const SLEEP = [15, 0, 60, 240]

/** The choices, with one of its own for a value that was set elsewhere. */
export function sleepChoices(stored: number): Array<[minutes: number, label: string]> {
  const own = stored > 0 && !SLEEP.includes(stored) ? [stored] : []
  const label = (m: number) => (m % 60 === 0 ? pluralize(m / 60, 'hour') : pluralize(m, 'minute'))
  return [...[...SLEEP, ...own].sort((a, b) => (a || 30) - (b || 30)).map((m): [number, string] => [m, label(m || 30)]), [-1, 'Never']]
}

const LIMITS = [1, 2, 3, 5, 10, 20]
export const limitChoices = (stored: number): number[] => (LIMITS.includes(stored) ? LIMITS : [...LIMITS, stored].sort((a, b) => a - b))

/** "a", "a and b", "a, b and c". */
export const list = (names: string[]) => (names.length < 2 ? (names[0] ?? '') : `${names.slice(0, -1).join(', ')} and ${names[names.length - 1]}`)
