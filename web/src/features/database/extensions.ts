// The extensions a Postgres can have, in the order a person looks for one.
import type { DBExtension } from '@/lib/types'

/** The order categories are read in; what an image has beyond Servera's comes last, as Other. */
const CATEGORIES = [
  'AI & search',
  'Geography',
  'Time series & analytics',
  'Graph',
  'Jobs & partitions',
  'Monitoring & tuning',
  'Security',
  'Foreign data',
  'Languages & development',
  'Data types',
  'Other',
]

/** What most databases reach for first. */
const POPULAR = ['vector', 'postgis', 'pg_cron', 'timescaledb', 'pg_trgm', 'pgcrypto', 'uuid-ossp', 'pg_stat_statements']

/** What some are called by everyone but PostgreSQL. */
const ALSO: Record<string, string> = { vector: 'pgvector', age: 'cypher', pg_trgm: 'trigram fuzzy', timescaledb: 'timescale' }

/** Installed, or installed by the deploy that is still to come. */
export const isChosen = (e: DBExtension) => !!e.installed || e.declared

/** Those someone chose: every database has PL/pgSQL, and it cannot go. */
export const chosen = (all: DBExtension[]) => all.filter((e) => isChosen(e) && e.name !== 'plpgsql')

/** "vector and 3 more": whose names are worth the room, the popular ones first. */
export function inShort(mine: DBExtension[]): string {
  const rank = (e: DBExtension) => (POPULAR.indexOf(e.name) + 1 || POPULAR.length + 1)
  const names = [...mine].sort((a, b) => rank(a) - rank(b) || a.name.localeCompare(b.name)).map((e) => e.name)
  return names.length > 2 ? `${names[0]} and ${names.length - 1} more` : names.join(', ') || 'None'
}

export interface Shelf {
  title: string
  items: DBExtension[]
}

/**
 * The list under its headings: those in `first` (installed when it was opened, so that none jumps
 * while others are added), then the popular ones, then the rest by category. A search looks at names,
 * descriptions and categories, and leaves the popular ones where they belong.
 */
export function shelves(all: DBExtension[], first: ReadonlySet<string>, query = ''): Shelf[] {
  const q = query.trim().toLowerCase()
  const found = all.filter(
    (e) => e.name !== 'plpgsql' && (!q || [e.name, e.comment ?? '', e.category, ALSO[e.name] ?? ''].some((t) => t.toLowerCase().includes(q))),
  )
  const rest = found.filter((e) => !first.has(e.name))
  const popular = q ? [] : POPULAR.flatMap((n) => rest.find((e) => e.name === n) ?? [])
  // A name that starts with what is typed is most likely the one that is meant.
  const near = (e: DBExtension) => (q && e.name.startsWith(q) ? 0 : 1)
  const order = (a: DBExtension, b: DBExtension) => near(a) - near(b) || a.name.localeCompare(b.name)
  const known = (c: string) => (CATEGORIES.includes(c) ? c : 'Other')
  return [
    { title: 'Installed', items: found.filter((e) => first.has(e.name)).sort(order) },
    { title: 'Popular', items: popular },
    ...CATEGORIES.map((title) => ({ title, items: rest.filter((e) => known(e.category) === title && !popular.includes(e)).sort(order) })),
  ].filter((s) => s.items.length > 0)
}
