// What a database's page says of tables that disappeared from it (ADR 0107), and what bringing them
// back would do.
import { atTime, pluralize } from '@/lib/format'
import { sentence } from '@/lib/sentence'
import type { BackPlan, DataLoss } from '@/lib/types'

/** What the server says, with its full stop. */
const whole = (text = '') => text.replace(/[^.!?…]$/, '$&.')

/** Whether Servera notices that tables of such a database disappear (MariaDB's engine is mysql too). */
export const losesTables = (engine?: string) => engine === 'postgres' || engine === 'mysql'

export type Step = 'reopen' | 'back'

export interface LossRow {
  title: string
  note: string
  /** It is about a single table or database: "Open It Again". */
  one: boolean
  /** The last try went wrong. */
  tone?: 'danger'
  /** Why nothing can be done now. */
  problem?: string
  /** What its button does next; none where nothing can be done. */
  step?: Step
  /** That is being done. */
  busy: boolean
}

/** What needs somebody on the database's own page: what is still open there, and was no deploy's doing. */
export const openLosses = (all: readonly DataLoss[], serviceId: string): DataLoss[] => all.filter((l) => l.serviceId === serviceId && l.state === 'open' && !l.quiet)

/** What a copy still has that its database misses, whoever looked at it meanwhile. */
export const lossOfCopy = (all: readonly DataLoss[], serviceId: string): DataLoss | undefined => all.find((l) => l.copy?.serviceId === serviceId && l.copy.state === 'ready' && l.endedWhy !== 'back')

/** The one that was brought back from a copy, which has done its work with it. */
export const endedByCopy = (all: readonly DataLoss[], serviceId: string): DataLoss | undefined => all.find((l) => l.copy?.serviceId === serviceId && l.endedWhy === 'back')

/** "The lost tables are back in postgres". */
export const backIn = (l: DataLoss) => `The lost ${l.title.startsWith('The database ') ? 'database is' : l.title.startsWith('The ') ? 'table is' : 'tables are'} back in ${l.service}`

/** "14 tables disappeared at 14:02". On the database's own page its name is said already. */
export function lossTitle(l: DataLoss, now?: number, elsewhere = false): string {
  const [from, inside] = [` from ${l.service}`, ` in ${l.service} `]
  const title = elsewhere ? l.title : l.title.endsWith(from) ? l.title.slice(0, -from.length) : l.title.replace(inside, () => ' ')
  return `${title} ${atTime(l.happenedAt, now, !l.exact)}`
}

/** One line of what is so now, and the one thing to do next. */
export function lossRow(l: DataLoss, now?: number, elsewhere = false): LossRow {
  const title = lossTitle(l, now, elsewhere)
  const one = l.title.startsWith('The ')
  const [they, theyAre] = one ? ['It', 'It is'] : ['They', 'They are']
  if (l.bringBack?.state === 'running') return { title, one, note: `${theyAre} being brought back.`, step: 'back', busy: true }
  if (l.copy?.state === 'preparing') return { title, one, note: `${theyAre} being opened again in a copy beside this database.`, step: 'reopen', busy: true }
  if (l.copy?.state === 'ready') {
    if (l.bringBack?.state === 'failed') return { title, one, note: `${they} could not be brought back: ${whole(l.bringBack.detail)}`, tone: 'danger', step: 'back', busy: false }
    return { title, one, note: `${theyAre} open again in a copy beside this database. ${whole(l.copy.detail)}`.trim(), step: 'back', busy: false }
  }
  const failed = l.copy?.state === 'failed' && `The copy could not be made: ${whole(l.copy.detail)}`
  // Why it cannot be done at all says more than why it did not work the last time.
  if (l.problem) return { title, one, note: l.detail, problem: whole(l.problem), busy: false }
  return failed ? { title, one, note: failed, tone: 'danger', step: 'reopen', busy: false } : { title, one, note: l.detail, step: 'reopen', busy: false }
}

/** "users", "audit.entries"; with the database's name where there is more than one. */
export function tableName(t: BackPlan['tables'][number], plan: BackPlan): string {
  const name = t.schema === 'public' || !t.schema ? t.name : `${t.schema}.${t.name}`
  return new Set(plan.tables.map((x) => x.database)).size > 1 ? `${t.database}: ${name}` : name
}

/** What would happen, in a sentence or two. */
export function planWords(plan: BackPlan, service: string): string {
  if (plan.problem) return sentence(whole(plan.problem))
  const n = (action: string) => plan.tables.filter((t) => t.action === action).length
  const made = n('create')
  const filled = n('fill')
  const all = [made > 0 && `${pluralize(made, 'table')} ${made === 1 ? 'is' : 'are'} created again`, filled > 0 && `${made > 0 ? filled : pluralize(filled, 'empty table')} ${filled === 1 ? 'is' : 'are'} filled`].filter(Boolean).join(' and ')
  // A key to or from a table that stayed is checked against its rows, which must not change meanwhile.
  const keys = plan.others.some((o) => o.kind === 'foreign key')
  // MySQL, which has no schemas, cannot take the making of a table back: they come first, at once, and the rows after.
  const inTwo = made > 0 && filled > 0 && plan.tables.some((t) => !t.schema)
  const how = inTwo ? 'Those that are gone come back first, all or none, and the empty ones are filled right after' : 'It is all or nothing'
  return [
    `${all || 'What belongs to them is made again'}, with everything ${made + filled === 1 ? 'it' : 'they'} held then. ${how}${keys ? '' : `, and nothing else in ${service} changes`}.`,
    keys && `${made + filled === 1 ? 'Its' : 'Their'} foreign keys to and from other tables come back too, and writes to those wait until it is done.`,
    filled > 0 && `Writes to ${filled === 1 ? 'the table that is' : 'the tables that are'} filled wait until it is done.`,
  ]
    .filter(Boolean)
    .join(' ')
}
