import { sentence } from '@/lib/sentence'
import type { ChannelProblem, NotificationChannel, NotificationSettings } from '@/lib/types'

export type ChannelKind = NotificationChannel['kind']

/** The kinds of channel, in the order they are offered. */
export const KINDS: ReadonlyArray<{ kind: ChannelKind; label: string }> = [
  { kind: 'slack', label: 'Slack' },
  { kind: 'discord', label: 'Discord' },
  { kind: 'telegram', label: 'Telegram' },
  { kind: 'email', label: 'Email' },
  { kind: 'webhook', label: 'Webhook' },
]

/** What a channel is told: what fails, everything, or only of the servers. "some" is a list made through the API. */
export type Scope = 'problems' | 'all' | 'servers' | 'some'

type Events = Pick<NotificationSettings, 'events' | 'problemEvents' | 'platformEvents'>

const same = (a: string[], b?: string[]) => a.length === b?.length && a.every((e) => b.includes(e))

export function scopeOf(events: string[], d: Events): Scope {
  if (same(events, d.events)) return 'all'
  if (same(events, d.problemEvents)) return 'problems'
  return same(events, d.platformEvents) ? 'servers' : 'some'
}

/** A choice as the API takes it. */
export function eventsOf(scope: Exclude<Scope, 'some'>, d: Events): string[] {
  return { all: ['*'], problems: d.problemEvents, servers: d.platformEvents }[scope]
}

/** Where a channel goes, as far as it is known. */
export interface Target {
  url?: string
  botToken?: string
  chatId?: string
  chatName?: string
  email?: string
}

/** What a channel is called when nobody named it: where it goes, or its kind, counted when that is taken. */
export function defaultName(kind: ChannelKind, target: Target, taken: string[]): string {
  const label = KINDS.find((k) => k.kind === kind)?.label ?? kind
  const name = { slack: '', discord: '', telegram: target.chatName, email: target.email?.trim(), webhook: hostOf(target.url) }[kind] || label
  return counted(name, taken)
}

/** A name nobody has: itself, or with the first number that is free. */
export function counted(name: string, taken: string[]): string {
  if (!taken.includes(name)) return name
  let n = 2
  while (taken.includes(`${name} ${n}`)) n++
  return `${name} ${n}`
}

/**
 * What a channel is called once it goes to target. One that is called after where it went is called
 * after where it goes now; any other name was given to it, and stays.
 */
export function nameAfter(c: Pick<NotificationChannel, 'kind' | 'name' | 'target' | 'chatName'>, target: Target, taken: string[]): string {
  const went: Target = { url: c.target, email: c.target, chatName: c.chatName }
  const moved = Object.keys(target).length > 0
  return moved && c.name === defaultName(c.kind, went, []) ? defaultName(c.kind, { ...went, ...target }, taken) : c.name
}

function hostOf(url = ''): string {
  try {
    return new URL(url.trim()).host
  } catch {
    return ''
  }
}

/** What went wrong and what to do, in one line. */
export const inOneLine = (p: ChannelProblem) => sentence(p.fix ? `${p.summary}. ${p.fix}` : p.summary)
