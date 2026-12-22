import { bytes, count, duration, latency, percent, relativeTime, short } from '@/lib/format'
import type { DBFinding, EngineHealth, PGHealth, RedisHealth } from '@/lib/types'
import type { Sort } from './filters'
import type { GridColumn } from './grid'
import { sentence } from './format'

export type Health = PGHealth | RedisHealth | EngineHealth

const WEIGHT: Record<DBFinding['level'], number> = { critical: 0, warning: 1, info: 2, good: 3 }

/** What a person should see to, the worst first. What is well needs no word. */
export const toSee = (findings: DBFinding[]): DBFinding[] =>
  findings.filter((f) => f.level !== 'good').sort((a, b) => WEIGHT[a.level] - WEIGHT[b.level])

/** The lists that open out of the numbers, as the address calls them. */
export type ListName = 'tables' | 'queries' | 'indexes' | 'commands'

/** One line of the numbers. */
export interface Fact {
  name: string
  value?: string
  /** What the number means, for whoever points at it. */
  hint?: string
  opens?: ListName
}

export interface ListRow {
  /** What it is: a table as the address names it, a query, a command. */
  id: string
  cells: string[]
  /** What each cell is ordered by. */
  by: Array<string | number>
}

export interface List {
  title: string
  columns: GridColumn[]
  /** The order it opens in. */
  sort: Sort
  rows: ListRow[]
}

export function factsOf(h: Health): Fact[] {
  if ('info' in h) return redisFacts(h.info)
  return 'engine' in h ? engineFacts(h) : postgresFacts(h)
}

export function listOf(h: Health, name: string | undefined): List | undefined {
  if ('info' in h) return name === 'commands' ? commandList(h.info) : undefined
  if ('engine' in h) return name === 'tables' ? objectList(h) : undefined
  if (name === 'tables') return tableList(h)
  return name === 'queries' ? queryList(h) : undefined
}

/** The rows by one of their columns; equal ones keep their order. */
export function inOrder(list: List, sort: Sort): ListRow[] {
  const i = list.columns.findIndex((c) => c.name === sort.column)
  const way = sort.desc ? -1 : 1
  return [...list.rows].sort((a, b) => {
    const [x, y] = [a.by[i], b.by[i]]
    return way * (typeof x === 'number' && typeof y === 'number' ? x - y : String(x).localeCompare(String(y)))
  })
}

const text = (name: string): GridColumn => ({ name, kind: 'text' })
const number = (name: string): GridColumn => ({ name, kind: 'number', end: true })
const row = (id: string, cells: Array<[shown: string, by: string | number]>): ListRow => ({ id, cells: cells.map((c) => c[0]), by: cells.map((c) => c[1]) })
const share = (part: number, whole: number) => percent((part / whole) * 100)
/** Milliseconds added up over many calls. */
const total = (ms: number) => (ms < 1000 ? latency(ms) : duration(ms))

// ---- PostgreSQL -----------------------------------------------------------------------------------

function postgresFacts(h: PGHealth): Fact[] {
  const { hit, read, commits, rollbacks } = h.cache
  const facts: Fact[] = []
  if (h.statements?.length) facts.push({ name: 'Slowest queries', opens: 'queries' })
  facts.push(
    { name: 'Tables', value: `${count(h.tables.length)} · ${bytes(h.databaseBytes)}`, opens: h.tables.length > 0 ? 'tables' : undefined },
    { name: 'Connections', value: `${count(h.connections.total)} of ${count(h.maxConnections)}`, hint: `${count(h.connections.active)} active, ${count(h.connections.idle)} idle` },
  )
  // What is not in memory: close to the end a share of 99.x % would only say "100%".
  if (hit + read > 0) facts.push({ name: 'Read from disk', value: share(read, hit + read), hint: `Of ${short(hit + read)} reads since the statistics were reset, the others came from memory` })
  if (rollbacks > 0) facts.push({ name: 'Rolled back', value: share(rollbacks, commits + rollbacks), hint: `Of ${short(commits + rollbacks)} transactions since the statistics were reset` })
  return facts
}

function tableList(h: PGHealth): List {
  return {
    title: 'Tables',
    columns: [text('Table'), number('Rows'), number('Data'), number('Indexes'), number('Dead rows'), text('Vacuumed')],
    sort: { column: 'Data', desc: true },
    rows: h.tables.map((t) => {
      const name = t.schema === 'public' ? t.name : `${t.schema}.${t.name}`
      return row(`${t.schema}.${t.name}`, [
        [name, name],
        [count(t.rows), t.rows],
        [bytes(t.dataBytes), t.dataBytes],
        [bytes(t.indexBytes), t.indexBytes],
        [count(t.dead), t.dead],
        [t.lastVacuum ? relativeTime(t.lastVacuum) : 'never', t.lastVacuum ? new Date(t.lastVacuum).getTime() : 0],
      ])
    }),
  }
}

function queryList(h: PGHealth): List {
  return {
    title: 'Slowest Queries',
    columns: [text('Query'), number('Average'), number('Calls'), number('Total')],
    sort: { column: 'Total', desc: true },
    rows: (h.statements ?? []).map((s) =>
      row(s.query, [
        [s.query, s.query],
        [latency(s.meanMs), s.meanMs],
        [count(s.calls), s.calls],
        [total(s.totalMs), s.totalMs],
      ]),
    ),
  }
}

/** The statement that takes an index away without holding up whoever reads or writes the table. */
export const dropIndex = (i: { schema: string; name: string }) => `drop index concurrently ${quoted(i.schema)}.${quoted(i.name)}`

const quoted = (name: string) => `"${name.replaceAll('"', '""')}"`

// ---- MySQL, MariaDB and MongoDB -------------------------------------------------------------------

function engineFacts(h: EngineHealth): Fact[] {
  const { current, max } = h.connections
  return [
    { name: h.engine === 'mongo' ? 'Collections' : 'Tables', value: `${count(h.objects.length)} · ${bytes(h.sizeBytes)}`, opens: h.objects.length > 0 ? 'tables' : undefined },
    // MongoDB allows as many as the system does, which says nothing.
    { name: 'Connections', value: max > 0 && h.engine !== 'mongo' ? `${count(current)} of ${count(max)}` : count(current) },
    ...h.numbers.map((n) => ({ name: n.label, value: n.value, hint: n.hint && sentence(n.hint) })),
  ]
}

function objectList(h: EngineHealth): List {
  const mongo = h.engine === 'mongo'
  // Only where a table has none is it worth a column.
  const keys = h.objects.some((o) => !o.hasPk)
  return {
    title: mongo ? 'Collections' : 'Tables',
    columns: [text(mongo ? 'Collection' : 'Table'), number(mongo ? 'Documents' : 'Rows'), number('Size'), number('Indexes'), ...(keys ? [text('Primary key')] : [])],
    sort: { column: 'Size', desc: true },
    rows: h.objects.map((o) =>
      row(`${o.schema}.${o.name}`, [
        [`${o.schema}.${o.name}`, `${o.schema}.${o.name}`],
        // InnoDB only estimates how many there are.
        [`${mongo ? '' : '~'}${count(o.rows)}`, o.rows],
        [bytes(o.bytes), o.bytes],
        [bytes(o.indexBytes), o.indexBytes],
        ...(keys ? [[o.hasPk ? 'yes' : 'none', o.hasPk ? 1 : 0] as [string, number]] : []),
      ]),
    ),
  }
}

// ---- Redis and Valkey -----------------------------------------------------------------------------

type Info = RedisHealth['info']

/** A line of INFO that holds several numbers: "keys=954,expires=804". */
const numbersIn = (line: string): Record<string, number> => Object.fromEntries(line.split(',').map((p) => p.split('=')).map(([k, v]) => [k, Number(v)]))

function redisFacts(info: Info): Fact[] {
  const at = (section: string, name: string) => info[section]?.[name]
  const n = (section: string, name: string) => Number(at(section, name) ?? 0)
  const [hits, misses, used, most, saved] = [n('stats', 'keyspace_hits'), n('stats', 'keyspace_misses'), n('memory', 'used_memory'), n('memory', 'maxmemory'), n('persistence', 'rdb_last_save_time')]
  const policy = at('memory', 'maxmemory_policy')
  const appends = at('persistence', 'aof_enabled') === '1'
  const databases = Object.entries(info.keyspace ?? {}).map(([name, line]) => ({ name, keys: 0, expires: 0, ...numbersIn(line) }))
  const keys = (name: string, d: { keys: number; expires: number }): Fact => ({ name, value: d.expires > 0 ? `${count(d.keys)} · ${count(d.expires)} expire` : count(d.keys) })
  const facts: Fact[] = [
    most > 0
      ? { name: 'Memory', value: `${bytes(used)} of ${bytes(most)}`, hint: policy === 'noeviction' ? 'At the limit new writes fail (noeviction)' : `At the limit keys are evicted (${policy})` }
      : { name: 'Memory', value: bytes(used) },
    ...(databases.length > 1 ? databases.map((d) => keys(`Keys in ${d.name}`, d)) : [keys('Keys', databases[0] ?? { keys: 0, expires: 0 })]),
    { name: 'Clients', value: count(n('clients', 'connected_clients')) },
    { name: 'Commands', value: `${count(n('stats', 'instantaneous_ops_per_sec'))}/s`, opens: info.commandstats ? 'commands' : undefined },
  ]
  if (hits + misses > 0) facts.push({ name: 'Hit rate', value: share(hits, hits + misses), hint: `Of ${short(hits + misses)} reads since it started, how many found their key` })
  facts.push(
    { name: 'Last snapshot', value: saved > 0 ? relativeTime(new Date(saved * 1000).toISOString()) : 'Never' },
    { name: 'Append-only file', value: appends ? 'On' : 'Off', hint: appends ? 'Every write is kept' : 'After a crash it goes back to the last snapshot' },
  )
  return facts
}

function commandList(info: Info): List {
  return {
    title: 'Commands',
    columns: [text('Command'), number('Calls'), number('Average'), number('Total')],
    sort: { column: 'Calls', desc: true },
    rows: Object.entries(info.commandstats ?? {}).map(([key, line]) => {
      const { calls = 0, usec = 0, usec_per_call: each = 0 } = numbersIn(line)
      // INFO writes a command and its part as "config|get".
      const name = key.replace(/^cmdstat_/, '').replace('|', ' ').toUpperCase()
      return row(name, [
        [name, name],
        [count(calls), calls],
        [each < 1000 ? `${short(Math.max(each, 0.1))} µs` : latency(each / 1000), each],
        [total(usec / 1000), usec],
      ])
    }),
  }
}
