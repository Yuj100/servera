import type { SourceLogoKind } from '@/components/SourceLogo'
import { sentence } from '@/lib/sentence'
import type { GitConnection, GitHubStatus, RegistryCredential } from '@/lib/types'

export type Installation = NonNullable<GitHubStatus['installations']>[number]

/** One line of Settings → Sources: an account somewhere, with what it lets Servera read. */
export interface Source {
  id: string
  logo: SourceLogoKind
  /** The account. */
  name: string
  /** Where it is an account. */
  where: string
  trouble?: { text: string; tone: 'danger' | 'warning' }
  /** What it is to the workspaces that may use it (ADR 0042): a login, "@token", "gitlab:<id>". */
  account?: string
  of: { app: true } | { token: true } | { installation: Installation } | { server: GitConnection } | { registry: RegistryCredential }
}

/** GitHub's accounts first, then the other Git servers, then what images come from: one list. */
export function sourcesOf(status: GitHubStatus | undefined, servers: GitConnection[], registries: RegistryCredential[]): Source[] {
  const out: Source[] = []
  const installations = status?.installations ?? []
  if (status?.configured && status.app && (status.error || installations.length === 0)) {
    out.push({
      id: 'github',
      logo: 'github',
      name: status.app.name,
      where: 'GitHub',
      trouble: status.error ? { text: status.error, tone: 'danger' } : { text: 'Not installed on an account yet, so it reads no repositories', tone: 'warning' },
      of: { app: true },
    })
  }
  for (const i of installations) {
    out.push({ id: `github-${i.id}`, logo: 'github', name: i.account, where: 'GitHub', trouble: installationTrouble(i), account: i.account.toLowerCase(), of: { installation: i } })
  }
  if (status?.staticToken) {
    out.push({ id: 'github-token', logo: 'github', name: 'SERVERA_GITHUB_TOKEN', where: 'GitHub', account: '@token', of: { token: true } })
  }
  for (const c of servers) {
    out.push({
      id: `git-${c.id}`,
      logo: c.flavor ?? c.kind,
      name: c.account,
      where: serverAddress(c.baseUrl),
      trouble: c.hookError ? { text: `${sentence(c.hookError).replace(/[^.!?…]$/, '$&.')} New commits are found within 30 seconds.`, tone: 'warning' } : undefined,
      account: `${c.kind}:${c.id}`,
      of: { server: c },
    })
  }
  for (const r of registries) {
    out.push({ id: `registry-${r.id}`, logo: registryLogo(r.registry), name: r.username, where: registryName(r.registry), of: { registry: r } })
  }
  return out
}

function installationTrouble(i: Installation): Source['trouble'] {
  if (!i.approved) return { text: 'Installed the app by itself, so it waits for your approval', tone: 'warning' }
  if (i.missingPermissions?.length) return { text: 'The app cannot show deployments on GitHub yet', tone: 'warning' }
}

/** A server's address as people say it; plain HTTP is worth the scheme. */
export function serverAddress(baseUrl: string): string {
  return baseUrl.replace(/^https:\/\//i, '').replace(/\/+$/, '')
}

/** A server's address as it is typed or pasted: "git.acme.dev/" is https://git.acme.dev. */
export function typedServer(typed: string): string {
  const base = typed.trim().replace(/\/+$/, '')
  if (!base) return ''
  return /^https?:\/\//i.test(base) ? base.replace(/^https?/i, (s) => s.toLowerCase()) : `https://${base}`
}

/** The registry a set of credentials is for, by the name people know. */
export function registryName(registry: string): string {
  return registry === 'docker.io' ? 'Docker Hub' : registry
}

export function registryLogo(registry: string): SourceLogoKind {
  const host = registry.split('/')[0]
  if (host === 'ghcr.io') return 'github'
  if (host === 'registry.gitlab.com') return 'gitlab'
  if (host === 'docker.io') return 'docker'
  return 'registry'
}

/** A registry as it is typed or pasted: "https://Ghcr.io/Acme/" is ghcr.io/acme. */
export function typedRegistry(typed: string): string {
  return typed
    .trim()
    .toLowerCase()
    .replace(/^https?:\/\//, '')
    .replace(/\/+$/, '')
}

/**
 * The accounts a workspace may use after one is given or taken away. "*" is every account, those to
 * come too: taking one away from it names the ones that stay.
 */
export function withAccount(accounts: string[], every: string[], account: string, on: boolean): string[] {
  if (accounts.includes('*')) return on ? accounts : every.filter((a) => a !== account)
  const rest = accounts.filter((a) => a !== account)
  return on ? [...rest, account] : rest
}

export const mayUse = (accounts: string[], account: string) => accounts.includes('*') || accounts.includes(account)
