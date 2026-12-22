import type { Environment, Webhook, WebhookEventInfo } from '@/lib/types'

/** What an address gets: Slack and Discord messages of their own, any other signed JSON (webhookFormat in internal/server/alerts.go). */
export function receiverOf(url: string): Webhook['format'] {
  if (!/^https?:/i.test(url)) return 'servera'
  try {
    const { hostname, pathname } = new URL(url)
    if (hostname === 'hooks.slack.com') return 'slack'
    if (/^(.+\.)?discord\.com$|^discordapp\.com$/.test(hostname) && pathname.startsWith('/api/webhooks/')) return 'discord'
  } catch {
    // Not an address yet.
  }
  return 'servera'
}

const RECEIVERS: Record<Webhook['format'], string> = { slack: 'Slack', discord: 'Discord', servera: '' }

/** What a webhook is called: its name, else who receives it. */
export const titleOf = (w: Pick<Webhook, 'name' | 'format' | 'url'>) => w.name || RECEIVERS[w.format] || w.url.replace(/^\w+:\/\//, '').replace(/\/.*$/, '')

/** What the server says is wrong with the address, to be read under its field; none when it is about something else. */
export const addressProblem = (message: string) => (/^url /i.test(message) ? message.replace(/^url (destination )?/i, 'The address ') : undefined)

/** What an event is called here: "Crashed" for deployment.crashed; one the catalog does not have keeps its type. */
export const eventLabel = (type: string, catalog: WebhookEventInfo[]) => (type === 'test' ? 'Test' : (catalog.find((e) => e.type === type)?.label ?? type))

export type Which = 'problems' | 'all' | 'some'

export const problemsOf = (catalog: WebhookEventInfo[]) => catalog.filter((e) => e.severity !== 'info').map((e) => e.type)

/** Which events a webhook sends, in one of the three ways they are chosen. */
export function whichOf(events: string[], catalog: WebhookEventInfo[]): Which {
  const problems = problemsOf(catalog)
  if (catalog.every((e) => events.includes(e.type))) return 'all'
  return events.length === problems.length && problems.every((t) => events.includes(t)) ? 'problems' : 'some'
}

/** What it sends and from where, a line each. */
export function sends(w: Webhook, catalog: WebhookEventInfo[], environments: Environment[]): string[] {
  const which = whichOf(w.events, catalog)
  const named = catalog.filter((e) => w.events.includes(e.type)).map((e) => e.label)
  return [
    which === 'all' ? 'Everything' : which === 'problems' ? 'Problems' : named.length > 3 ? `${named.length} events` : named.join(', '),
    environments
      .filter((e) => w.environmentIds.includes(e.id))
      .map((e) => e.name)
      .join(', '),
  ].filter(Boolean)
}

export interface HeaderRow {
  key: number
  name: string
  value: string
  /** The server has it already; it never tells the value. */
  stored?: boolean
}

/** What changes on the server: a value sets a header, null removes it, and a stored one left empty stays. */
export function headersInput(rows: HeaderRow[], stored: string[]): Record<string, string | null> {
  const out: Record<string, string | null> = {}
  const left = new Set(rows.map((r) => r.name.trim().toLowerCase()))
  for (const name of stored) if (!left.has(name.toLowerCase())) out[name] = null
  for (const r of rows) if (r.name.trim() && (r.value || !r.stored)) out[r.name.trim()] = r.value
  return out
}
