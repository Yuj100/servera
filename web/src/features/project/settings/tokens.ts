import { relativeTime, shortDate } from '@/lib/format'
import type { APIToken, Role } from '@/lib/types'

/** What a token may do at most (ADR 0021's roles). */
export const ACCESS = [
  { role: 'member', label: 'Deploy', hint: 'Deploys, and changes services, variables and domains' },
  { role: 'viewer', label: 'Read only', hint: 'Sees services, logs and usage, but not the variables' },
  { role: 'admin', label: 'Full', hint: 'Deletes and changes settings too, never beyond your own role' },
] as const
/** Not limited at all: only for a token that is not made for one project. */
export const UNLIMITED = { role: '', label: 'Same as yours', hint: 'Everything you can do yourself' } as const
export type Access = (typeof ACCESS)[number]['role'] | typeof UNLIMITED.role

const RANK: Record<Role, number> = { viewer: 0, member: 1, admin: 2, owner: 3 }

/** What one can give a token: no more than one may do oneself in the best of these roles. */
export function accessFor(roles: Role[], forProject: boolean) {
  // Who is in no workspace yet has nothing to look at either, and can still make one.
  const mine = Math.max(RANK.viewer, ...roles.map((r) => RANK[r]))
  const access = ACCESS.filter((a) => RANK[a.role] <= mine)
  // Who may only look gives the same with "Read only".
  return forProject || mine <= RANK.viewer ? access : [...access, UNLIMITED]
}

/** The same choices wherever a token is made; 0 is for ever. */
export const EXPIRES = [
  [30, 'In 30 days'],
  [90, 'In 90 days'],
  [365, 'In a year'],
  [0, 'Never'],
] as const

export interface TokenRow extends APIToken {
  state: 'live' | 'soon' | 'expired'
}

/** A token that ends within a week says so. */
const SOON = 7 * 86_400_000

/** The tokens made for this project alone, the last used first; those that ended come last. */
export function tokensOf(tokens: APIToken[], projectId: string, now: number): TokenRow[] {
  return tokens
    .filter((t) => t.projects?.length === 1 && t.projects[0] === projectId)
    .map((t): TokenRow => {
      const left = t.expiresAt ? new Date(t.expiresAt).getTime() - now : Infinity
      return { ...t, state: left <= 0 ? 'expired' : left < SOON ? 'soon' : 'live' }
    })
    .sort((a, b) => Number(a.state === 'expired') - Number(b.state === 'expired') || seen(b).localeCompare(seen(a)))
}

// One that was not used yet stands where it was made: a new one is at the top.
const seen = (t: APIToken) => t.lastUsedAt ?? t.createdAt

/** What tells one from the next, a line each. */
export function factsOf(t: TokenRow): string[] {
  return [
    `${t.prefix}…`,
    ACCESS.find((a) => a.role === t.role)?.label ?? 'Full',
    `Created ${relativeTime(t.createdAt)}`,
    t.expiresAt ? `${t.state === 'expired' ? 'Expired' : 'Expires'} ${shortDate(t.expiresAt)}` : 'Never expires',
  ]
}

/** One that does what would lose data or open it to strangers without a yes (ADR 0108). One that only reads has nothing to ask. */
export const doesNotAsk = (t: APIToken) => !t.asks && t.role !== 'viewer'

/** What is to be known of one without opening its menu: it ends soon, or it does not ask. One that ended has nothing more to say. */
export const noteOf = (t: { state: TokenRow['state']; expiresAt: string | null; doesNotAsk: boolean }) =>
  t.state !== 'expired' && [t.state === 'soon' && `Stops working ${relativeTime(t.expiresAt)}`, t.doesNotAsk && 'Does Not Ask'].filter(Boolean).join(' · ')

/** The ways to use a new token: as it is, in a shell, in an agent's settings (its MCP server). */
export function waysToUse(token: string, address: string): Record<'token' | 'shell' | 'agent', string> {
  const env = { SERVERA_URL: address, SERVERA_TOKEN: token }
  return {
    token,
    shell: `export SERVERA_URL=${address}\nexport SERVERA_TOKEN=${token}\nservera status`,
    agent: JSON.stringify({ mcpServers: { servera: { command: 'servera', args: ['mcp'], env } } }, null, 2),
  }
}
