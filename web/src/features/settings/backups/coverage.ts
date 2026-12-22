// What is backed up of everything there is: what is wrong first, then what has nothing.
import { nextRun } from '@/lib/backupSchedule'
import { sentence } from '@/lib/sentence'
import type { BackedUp } from '@/lib/types'
import { reasonOf } from '../../backups/reasons'
import { inSentence, moment } from '../../backups/words'

const HOUR = 3_600_000

export interface Covered {
  item: BackedUp
  /** When its newest backup is from, or that there is none. */
  value: string
  /** Why it is not what one would expect. */
  note?: string
  tone?: 'danger' | 'warning'
}

/** One line of the list. `elsewhere` is whether copies go to another storage at all. */
export function covered(item: BackedUp, elsewhere: boolean, now = Date.now()): Covered {
  const { kind, error, lastAt, schedule, running } = item
  const value = lastAt ? moment(lastAt, now) : 'None'
  if (error) return { item, value, note: kind === 'bucket' ? sentence(error) : reasonOf(error), tone: 'danger' }
  // A bucket's only backup is its copy elsewhere, made every hour.
  if (kind === 'bucket') return { item, value, note: lastAt ? undefined : elsewhere ? 'Its first copy is made within the hour' : 'Backed up once copies go elsewhere' }
  if (!schedule) return { item, value, note: lastAt ? 'No backups are scheduled' : undefined }
  if (!running) return { item, value, note: 'It does not run, so none are made' }
  if (!lastAt) return { item, value, note: 'The first one is made with its schedule' }
  const due = nextRun(schedule, Date.parse(lastAt))
  if (due !== null && now > due + 2 * HOUR) return { item, value, note: `One was due ${inSentence(new Date(due).toISOString(), now)}`, tone: 'warning' }
  return { item, value, note: elsewhere && !item.elsewhere ? 'On its own server only' : undefined }
}

const rank = (c: Covered) => (c.tone === 'danger' ? 0 : c.tone === 'warning' ? 1 : c.item.lastAt ? 3 : 2)

/** The whole list, what needs a look first; the rest stays in its projects' order. */
export const coverage = (list: readonly BackedUp[], elsewhere: boolean, now = Date.now()): Covered[] =>
  list
    .map((item) => covered(item, elsewhere, now))
    .map((c, i) => ({ c, i }))
    .sort((a, b) => rank(a.c) - rank(b.c) || a.i - b.i)
    .map(({ c }) => c)

const NOUNS: Array<[BackedUp['kind'], string]> = [
  ['database', 'databases'],
  ['volume', 'volumes'],
  ['bucket', 'buckets'],
]

export interface Summary {
  /** "Databases, volumes and buckets": what there is, so that nothing is named that is not there. */
  title: string
  /** "All 18", "16 of 18", "Nothing yet" */
  value: string
  /** Whose last backup failed, or else whose next one is late. */
  note?: string
  tone?: 'danger' | 'warning'
}

/** The list in one line. */
export function summary(rows: readonly Covered[]): Summary {
  const nouns = NOUNS.filter(([kind]) => rows.some((r) => r.item.kind === kind)).map(([, noun]) => noun)
  const said = nouns.length === 0 ? 'databases and volumes' : nouns.length > 1 ? `${nouns.slice(0, -1).join(', ')} and ${nouns[nouns.length - 1]}` : nouns[0]
  const total = rows.length
  const kept = rows.filter((r) => r.item.lastAt).length
  const title = said.charAt(0).toUpperCase() + said.slice(1)
  const value = total === 0 ? 'Nothing yet' : kept < total ? `${kept} of ${total}` : total === 1 ? 'Backed up' : total === 2 ? 'Both' : `All ${total}`
  const failed = rows.filter((r) => r.tone === 'danger')
  if (failed.length > 0) return { title, value, tone: 'danger', note: failed.length === 1 ? `The last backup of ${few(failed)} failed` : `The last backups of ${few(failed)} failed` }
  const late = rows.filter((r) => r.tone === 'warning')
  if (late.length > 0) return { title, value, tone: 'warning', note: late.length === 1 ? `The next backup of ${few(late)} is late` : `The next backups of ${few(late)} are late` }
  return { title, value }
}

/** "postgres in storefront and 2 others": most projects have a postgres. */
const few = ([{ item }, ...more]: readonly Covered[]) => `${item.name} in ${item.project}${more.length === 0 ? '' : more.length === 1 ? ' and 1 other' : ` and ${more.length} others`}`
