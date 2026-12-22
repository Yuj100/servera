import { ACCESS, doesNotAsk, UNLIMITED } from '@/features/project/settings/tokens'
import { relativeTime, shortDate } from '@/lib/format'
import type { APIToken } from '@/lib/types'
import { AGENTS, agentNamed } from './agents'

/** One row of Agents and Tokens: a token, or every sign-in of the CLI from one computer. */
export interface Key {
  id: string
  name: string
  /** `servera login` made it, not a person. */
  signIn: boolean
  /** The agent it is named after. */
  agent?: string
  /** More than one only for sign-ins: each `servera login` makes its own. */
  tokens: APIToken[]
  lastUsed: string | null
  /** When the last of its tokens stops working; null: never. */
  expiresAt: string | null
  /** At least one of its tokens loses data or opens it to strangers without a yes (ADR 0108). */
  doesNotAsk: boolean
  state: 'live' | 'soon' | 'expired'
}

const DAY = 86_400_000
/** A token that ends within this many days says so. */
const SOON = 7 * DAY

// `servera login` names what it makes after the computer it runs on, and after the agent that ran it. An
// agent's may be for one project; a token that a person limits has a role as well, or more than one.
const signIn = new RegExp(`^(CLI|Agent|${AGENTS.map((a) => a.name).join('|')}) on `)
const isSignIn = (t: APIToken) => !t.role && (t.projects?.length ?? 1) === 1 && signIn.test(t.name)
/** Its name, a sign-in's without the ending of a Mac's name on its network. */
export const nameOf = (t: APIToken) => (isSignIn(t) ? t.name.replace(/\.local$/, '') : t.name)

const latest = (dates: Array<string | null>) => dates.reduce<string | null>((a, b) => (b && (!a || b > a) ? b : a), null)

/** Agents and tokens as rows, by when each was last used; those that ended come last. */
export function keysOf(tokens: APIToken[], now: number): Key[] {
  const rows = new Map<string, APIToken[]>()
  for (const t of tokens) {
    const id = isSignIn(t) ? [nameOf(t), ...(t.projects ?? [])].join(' ') : t.id
    rows.set(id, [...(rows.get(id) ?? []), t])
  }
  return [...rows.values()]
    .map((ts): Key => {
      const [t] = ts
      const expiresAt = ts.some((x) => !x.expiresAt) ? null : latest(ts.map((x) => x.expiresAt))
      const left = expiresAt ? new Date(expiresAt).getTime() - now : Infinity
      return {
        id: t.id,
        name: nameOf(t),
        signIn: isSignIn(t),
        agent: agentNamed(t.name)?.id,
        tokens: ts,
        lastUsed: latest(ts.map((x) => x.lastUsedAt)),
        expiresAt,
        doesNotAsk: ts.some(doesNotAsk),
        state: left <= 0 ? 'expired' : left < SOON ? 'soon' : 'live',
      }
    })
    .sort((a, b) => Number(a.state === 'expired') - Number(b.state === 'expired') || seen(b).localeCompare(seen(a)))
}

// One that was not used yet stands where it was made: a new one is at the top.
const seen = (k: Key) => latest([k.lastUsed, ...k.tokens.map((t) => t.createdAt)]) ?? ''

/** What tells one from the next, a line each: what it may do and where, since when, until when. */
export function factsOf(k: Key, projectName: (id: string) => string): string[] {
  const [t] = k.tokens
  const access = t.role ? (ACCESS.find((a) => a.role === t.role)?.label ?? t.role) : UNLIMITED.label
  const first = k.tokens.map((x) => x.createdAt).sort()[0]
  const until = k.expiresAt && `${k.state === 'expired' ? 'Expired' : 'Expires'} ${shortDate(k.expiresAt)}`
  if (k.signIn)
    return [
      t.projects ? `Only ${t.projects.map(projectName).join(', ')}` : '',
      k.tokens.length > 1 ? `${k.tokens.length} sign-ins, the first ${relativeTime(first)}` : `Signed in ${relativeTime(first)}`,
      until || '',
    ].filter(Boolean)
  return [`${t.prefix}…`, `${access} · ${t.projects ? t.projects.map(projectName).join(', ') : 'all projects'}`, `Created ${relativeTime(first)}`, until || 'Never expires']
}

/** What signed in after `before` was looked at: the agent that was waited for. */
export const arrivedSince = (tokens: APIToken[], before: ReadonlySet<string>) => tokens.find((t) => !before.has(t.id) && isSignIn(t))
