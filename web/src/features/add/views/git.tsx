import { Link2, Settings2 } from 'lucide-react'
import { repoLabel, repoProvider, repoSource } from '@/lib/github'
import { relativeTime } from '@/lib/format'
import { mayUse } from '@/lib/sources'
import type { GitHubRepo } from '@/lib/types'
import { findRepos, knownRepo, type FoundRepo } from '../find'
import { Glyph, RepoMark } from '../marks'
import type { GitServer, Item, Step, Use, View } from '../steps'
import { understand } from '../understand'
import type { World } from '../world'
import { nothing } from './catalogue'

type At<T extends Step['at']> = Extract<Step, { at: T }>

export function gitView(text: string, { use }: At<'git'>, w: World): View {
  const { data: repos = [], pending, error } = w.repos
  const ask = repos.length > 0 || pending ? 'Search, or paste a link' : 'Paste a repository’s link'
  const linked = repoLinks(text, use, w)
  if (linked.length) return { ask, items: linked }
  if (pending) return { ask, items: [], waiting: true }
  if (error) return { ask, items: [{ id: 'again', name: 'Try Again', act: w.readRepos }], note: { text: error, bad: true } }

  const ways = connectItems(w)
  const trip = w.trip ? { text: w.trip, bad: true } : undefined
  if (!repos.length && !text.trim()) {
    if (w.github.pending) return { ask, items: [], waiting: true }
    return { ask, items: ways, note: ways.length ? trip : { text: 'No Git account is connected yet. An administrator connects one in Settings.' } }
  }
  const found = findRepos(repos, text)
  // What is not here may be in an account that is not connected yet.
  const another = { id: 'connect', mark: <Glyph of={Link2} />, name: repos.length ? 'Connect Another Account…' : 'Connect an Account…', act: () => w.go({ at: 'connect' }) }
  return {
    ask,
    items: [...found.map((r) => repoItem(r, use, w)), ...(ways.length && (!text.trim() || !found.length) ? [another] : [])],
    note: found.length ? trip : { text: repos.length ? `None of your repositories is called “${text.trim()}”` : 'This is not a link to a repository' },
  }
}

export const repoItem = (r: GitHubRepo, use: Use, w: World): Item => {
  const slash = r.fullName.lastIndexOf('/') + 1
  return {
    id: `repo:${repoSource(r)}`,
    mark: <RepoMark provider={r.provider} />,
    of: r.fullName.slice(0, slash),
    name: r.fullName.slice(slash),
    end: relativeTime(r.pushedAt),
    act: () => w.pick({ is: 'repo', repo: repoSource(r), known: r }, use),
    ahead: () => w.peek({ is: 'repo', repo: repoSource(r), known: r }),
  }
}

/** The repositories an address or owner/name can mean: what is typed as "acme/shop" may also be the beginning of a name. */
export function repoLinks(text: string, use: Use, w: World): Item[] {
  const known = w.repos.data ?? []
  return understand(text)
    .filter((m) => m.is === 'repo')
    .filter((m) => text.includes(':') || !findRepos(known, text).length || knownRepo(known, m.repo))
    .map((m) => ({
      id: `repo:${m.repo}`,
      mark: <RepoMark provider={repoProvider(m.repo)} />,
      verb: use.for === 'app' ? 'Deploy' : undefined,
      name: repoLabel(m.repo),
      about: [m.rootDir, m.branch].filter(Boolean).join(', ') || undefined,
      act: () => w.pick({ ...m, known: knownRepo(known, m.repo) }, use),
      ahead: () => w.peek({ ...m, known: knownRepo(known, m.repo) }),
    }))
}

export function appsView(text: string, { repo, apps, use }: At<'apps'>, w: World): View {
  const label = repoLabel(repo.repo)
  const typed = text.trim().replace(/^\/+|\/+$/g, '')
  const shown = apps.filter((a) => (a || label).toLowerCase().includes(typed.toLowerCase()))
  const one = (rootDir: string): Item => ({ id: `app:${rootDir}`, name: rootDir || 'The Whole Repository', act: () => w.begin({ ...code(repo), rootDir: rootDir || undefined }, use) })
  return {
    ask: `Which app of ${label.split('/').at(-1)}?`,
    items: [
      ...(!typed && use.for === 'app' ? [{ id: 'all', name: `All ${apps.length} Apps`, act: () => w.create.apps(code(repo), apps) }] : []),
      ...shown.map(one),
      ...(typed ? (shown.length ? [] : [one(typed)]) : apps.includes('') ? [] : [one('')]),
    ],
  }
}

export function folderView(text: string, { repo, folders, runtime }: At<'folder'>, w: World): View {
  const typed = text.trim().replace(/^\/+|\/+$/g, '')
  const shown = folders.filter((f) => f.toLowerCase().includes(typed.toLowerCase()))
  return {
    ask: `Which folder has ${runtime.entry}?`,
    items: [...shown, ...(typed && !shown.length ? [typed] : [])].map((rootDir) => ({
      id: `folder:${rootDir}`,
      name: rootDir || 'The Whole Repository',
      act: () => w.create.functionOf(runtime, { ...code(repo), rootDir: rootDir || undefined }),
    })),
  }
}

export const code = ({ repo, branch, rootDir }: FoundRepo) => ({ repo, branch, rootDir })

/** Servers whose public repositories are read without an account (publicServers in gitconn.go), as GitHub's are. */
const OPEN: Record<string, string> = { 'https://gitlab.com': 'GitLab', 'https://codeberg.org': 'Codeberg' }

/** A repository that Servera could not read: it is private or not there, or nobody has connected its server. */
export function unreadView(text: string, { repo, use }: At<'unread'>, w: World): View {
  if (text.trim()) return gitView(text, { at: 'git', use }, w)
  const ask = 'Paste another link'
  // None for GitHub, whose repositories are written owner/name.
  const server = /^https?:\/\/[^/]+/i.exec(repo.repo)?.[0].toLowerCase()
  if (!server && w.github.pending) return { ask, items: [], waiting: true }
  const read = !server || server in OPEN || w.repos.data?.some((r) => repoSource(r).startsWith(`${server}/`))
  const label = repoLabel(repo.repo)
  const why = read ? `${label} is private, or it does not exist` : `Nobody has connected ${label.split('/')[0]}: only a public repository can be deployed from it`
  const ways = server ? kindsOf(server).map((kind) => serverItem(kind, w, server)) : githubItems(w)
  return {
    ask,
    note: { text: w.admin ? why : `${why}. An administrator connects accounts in Settings.` },
    items: [...(w.admin ? ways : []), { id: 'anyway', mark: <Glyph of={Link2} />, name: 'Deploy It Anyway', act: () => w.begin(code(repo), use) }],
  }
}

// ---- connecting an account -----------------------------------------------------------------------

export function connectView(text: string, w: World): View {
  const ask = 'Which account?'
  if (w.github.pending) return { ask, items: [], waiting: true }
  const items = connectItems(w).filter((i) => i.name.toLowerCase().includes(text.trim().toLowerCase()))
  return { ask, items, note: items.length ? undefined : nothing(text) }
}

/** The ways to a repository that is not public, for who may connect them: accounts are the installation's. */
export function connectItems(w: World): Item[] {
  if (!w.admin) return []
  return [...githubItems(w), serverItem('gitlab', w), serverItem('gitea', w)]
}

/** A server that is connected with a token: which one is asked, unless a link has said it. */
const serverItem = (kind: GitServer, w: World, address?: string): Item => ({
  id: kind,
  mark: <RepoMark provider={kind} />,
  verb: 'Connect',
  name: `${address ? (OPEN[address] ?? `${SERVERS[kind].name} on ${hostOf(address)}`) : SERVERS[kind].name}…`,
  act: () => w.go(address ? { at: 'token', kind, address } : { at: 'server', kind }),
})

/** What may answer at an address: its name says it, or it can be either. */
function kindsOf(address: string): GitServer[] {
  const provider = repoProvider(`${address}/a/b`)
  if (provider !== 'git') return [provider === 'gitlab' ? 'gitlab' : 'gitea']
  return /\b(bitbucket\.org|dev\.azure\.com|sr\.ht)$/i.test(address) ? [] : ['gitlab', 'gitea']
}

function githubItems({ github: { data: github }, workspace, workspaceId, connectGitHub, installGitHub, openSources, go }: World): Item[] {
  const mark = <RepoMark provider="github" />
  if (!github?.configured) {
    return [
      { id: 'github', mark, verb: 'Connect', name: 'GitHub', act: () => connectGitHub() },
      { id: 'organization', mark, verb: 'Connect', name: 'a GitHub Organization…', act: () => go({ at: 'organization' }) },
    ]
  }
  if (!github.app) return []
  if (!github.installations?.length) return [{ id: 'install', mark, name: 'Choose Repositories on GitHub', act: installGitHub }]
  const mine = github.workspaces?.find((x) => x.id === workspaceId)
  if (mine && !github.installations.some((i) => mayUse(mine.accounts, i.account.toLowerCase()))) return [{ id: 'sources', mark: <Glyph of={Settings2} />, name: `Choose the Accounts of ${workspace}…`, act: openSources }]
  // GitHub installs a private app only on the account that owns it.
  return github.app.public
    ? [{ id: 'install', mark, verb: 'Connect', name: 'Another GitHub Account', act: installGitHub }]
    : [{ id: 'install', mark, verb: 'Connect', name: 'Another GitHub Account', about: 'Make the app public on GitHub first', href: github.app.advancedUrl }]
}

export function organizationView(text: string, w: World): View {
  const name = text.trim().replace(/^(?:https?:\/\/)?github\.com\//i, '').replace(/^@/, '')
  const fits = /^[a-z0-9](?:[a-z0-9-]{0,38})$/i.test(name)
  return {
    ask: 'The organization’s name on GitHub',
    items: fits ? [{ id: 'connect', mark: <RepoMark provider="github" />, verb: 'Connect', name, act: () => w.connectGitHub(name) }] : [],
    note: name && !fits ? { text: 'A name on GitHub has only letters, digits and dashes' } : undefined,
  }
}

const SERVERS: Record<GitServer, { name: string; host: string; provider: 'gitlab' | 'forgejo' }> = {
  gitlab: { name: 'GitLab', host: 'gitlab.com', provider: 'gitlab' },
  gitea: { name: 'Gitea or Forgejo', host: 'codeberg.org', provider: 'forgejo' },
}
const hostOf = (address: string) => address.replace(/^https?:\/\//, '')

export function serverView(text: string, { kind }: At<'server'>, w: World): View {
  const { name, host, provider } = SERVERS[kind]
  const typed = text.trim().replace(/\/+$/, '')
  const address = /^https?:\/\//i.test(typed) ? typed : `https://${typed || host}`
  const fits = /^https?:\/\/[\w.-]+(?::\d+)?(?:\/[\w./-]*)?$/i.test(address) && (address.includes('.') || address.includes('localhost'))
  return {
    ask: `The address of your ${name}`,
    items: fits ? [{ id: address, mark: <RepoMark provider={typed ? repoProvider(`${address}/a/b`) : provider} />, name: address.replace(/^https:\/\//, ''), act: () => w.go({ at: 'token', kind, address }) }] : [],
    note: fits ? undefined : { text: 'This is not an address' },
  }
}

/** Where each server makes a token, with what it must allow filled in, or else said. */
const TOKENS: Record<GitServer, { page: (address: string) => string; rights?: string }> = {
  gitlab: { page: (a) => `${a}/-/user_settings/personal_access_tokens?name=Servera&scopes=api,read_repository` },
  gitea: { page: (a) => `${a}/user/settings/applications`, rights: 'repository: read and write, user: read' },
}

export function tokenView(text: string, { kind, address }: At<'token'>, w: World): View {
  const host = hostOf(address)
  const { page, rights } = TOKENS[kind]
  const mark = <RepoMark provider={kind === 'gitlab' ? 'gitlab' : repoProvider(`${address}/a/b`)} />
  return {
    ask: `Paste a token from ${host}`,
    secret: true,
    note: address.startsWith('http:') ? { text: 'Without HTTPS the token travels unprotected: only for a server on your own network' } : undefined,
    items: text.trim()
      ? [{ id: 'connect', mark, verb: 'Connect', name: host, act: () => w.connectServer(kind, address, text.trim()) }]
      : [{ id: 'token', mark, name: `Make One on ${host}`, about: rights, href: page(address) }],
  }
}
