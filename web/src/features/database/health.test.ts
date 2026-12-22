import { describe, expect, it } from 'vitest'
import type { DBFinding, EngineHealth, PGHealth, RedisHealth } from '@/lib/types'
import { dropIndex, factsOf, inOrder, listOf, toSee } from './health'

const table = (over: object) => ({ schema: 'public', name: 'orders', rows: 14310, dead: 3, bytes: 3_350_528, dataBytes: 2_850_816, indexBytes: 458_752, seqScans: 1, idxScans: 1, lastVacuum: null, lastAnalyze: null, ...over })
const postgres = {
  version: '18.7',
  databaseBytes: 80_647_871,
  maxConnections: 100,
  connections: { total: 12, active: 2, idle: 10, idleInTransaction: 0, waiting: 0 },
  cache: { hit: 999_000, read: 1000, commits: 980, rollbacks: 20, deadlocks: 0, tempBytes: 0 },
  statements: [{ query: 'select 1', calls: 1200, totalMs: 90_000, meanMs: 75, rows: 1 }],
  tables: [table({}), table({ schema: 'billing', name: 'invoices', dead: 900, dataBytes: 4000, lastVacuum: '2026-12-01T10:00:00Z' })],
  unusedIndexes: [],
  findings: [],
} as unknown as PGHealth

const of = (h: Parameters<typeof factsOf>[0]) => Object.fromEntries(factsOf(h).map((f) => [f.name, f.value]))

describe('what a person should see to', () => {
  it('leaves out what is well and begins with the worst', () => {
    const f = (level: DBFinding['level'], title: string) => ({ level, title }) as DBFinding
    expect(toSee([f('good', 'a'), f('info', 'b'), f('critical', 'c'), f('warning', 'd')]).map((x) => x.title)).toEqual(['c', 'd', 'b'])
  })
})

describe('the numbers', () => {
  it('of a PostgreSQL database', () => {
    expect(of(postgres)).toEqual({ 'Slowest queries': undefined, Tables: '2 · 77 MB', Connections: '12 of 100', 'Read from disk': '0.1%', 'Rolled back': '2%' })
  })
  it('of a new one, that nobody asked anything yet', () => {
    const none = { ...postgres, statements: null, tables: [], cache: { ...postgres.cache, hit: 0, read: 0, rollbacks: 0 } } as PGHealth
    expect(of(none)).toEqual({ Tables: '0 · 77 MB', Connections: '12 of 100' })
    expect(factsOf(none).every((f) => !f.opens)).toBe(true)
  })
  it('of MySQL and MongoDB, with those the server counts', () => {
    const h = { engine: 'mysql', version: '9.7', uptimeSeconds: 1, sizeBytes: 2048, connections: { current: 3, max: 151 }, numbers: [{ label: 'Queries', value: '2/s', hint: 'since it started' }], objects: [], findings: [], long: [] } as EngineHealth
    expect(factsOf(h)).toEqual([
      { name: 'Tables', value: '0 · 2 KB', opens: undefined },
      { name: 'Connections', value: '3 of 151' },
      { name: 'Queries', value: '2/s', hint: 'Since it started' },
    ])
    expect(of({ ...h, engine: 'mongo', connections: { current: 6, max: 101_545 } } as EngineHealth)).toMatchObject({ Collections: '0 · 2 KB', Connections: '6' })
  })
  const redis = (over: Record<string, Record<string, string>> = {}) =>
    ({
      findings: [],
      slowLog: 0,
      info: {
        memory: { used_memory: '1048576', maxmemory: '0', maxmemory_policy: 'noeviction' },
        keyspace: { db0: 'keys=954,expires=804,avg_ttl=20332370' },
        stats: { keyspace_hits: '900', keyspace_misses: '100', instantaneous_ops_per_sec: '12' },
        clients: { connected_clients: '3' },
        persistence: { rdb_last_save_time: '0', aof_enabled: '1' },
        ...over,
      },
    }) as unknown as RedisHealth
  it('of Redis', () => {
    expect(of(redis())).toEqual({ Memory: '1 MB', Keys: '954 · 804 expire', Clients: '3', Commands: '12/s', 'Hit rate': '90%', 'Last snapshot': 'Never', 'Append-only file': 'On' })
  })
  it('of Redis with a limit, several databases, or nothing in it', () => {
    const h = redis({ memory: { used_memory: '1048576', maxmemory: '2097152', maxmemory_policy: 'allkeys-lru' }, keyspace: { db0: 'keys=1,expires=0', db3: 'keys=2,expires=0' } })
    expect(of(h)).toMatchObject({ Memory: '1 MB of 2 MB', 'Keys in db0': '1', 'Keys in db3': '2' })
    expect(factsOf(h)[0].hint).toBe('At the limit keys are evicted (allkeys-lru)')
    expect(of(redis({ keyspace: {} }))).toMatchObject({ Keys: '0' })
  })
})

describe('the lists behind them', () => {
  const names = (list: ReturnType<typeof listOf>, sort: { column: string; desc: boolean }) => inOrder(list!, sort).map((r) => r.cells[0])
  it('orders tables by any column, by what the numbers are', () => {
    const list = listOf(postgres, 'tables')
    expect(names(list, list!.sort)).toEqual(['orders', 'billing.invoices'])
    expect(names(list, { column: 'Dead rows', desc: true })).toEqual(['billing.invoices', 'orders'])
    expect(names(list, { column: 'Vacuumed', desc: false })).toEqual(['orders', 'billing.invoices'])
    expect(names(list, { column: 'Table', desc: false })).toEqual(['billing.invoices', 'orders'])
    expect(list!.rows[0]).toMatchObject({ id: 'public.orders', cells: ['orders', '14,310', '2.7 MB', '448 KB', '3', 'never'] })
  })
  it('says which tables have no key only when one has none', () => {
    const o = { schema: 'app', name: 'log', rows: 5, bytes: 10, indexBytes: 0 }
    const h = (hasPk: boolean) => ({ engine: 'mysql', objects: [{ ...o, hasPk }] }) as EngineHealth
    expect(listOf(h(true), 'tables')!.columns).toHaveLength(4)
    expect(listOf(h(false), 'tables')!.rows[0].cells).toEqual(['app.log', '~5', '10 B', '0 B', 'none'])
  })
  it('reads what Redis counted of its commands', () => {
    const info = { commandstats: { 'cmdstat_config|get': 'calls=3,usec=14,usec_per_call=4.67,rejected_calls=0', cmdstat_eval: 'calls=25,usec=112264,usec_per_call=4490.56' } }
    const list = listOf({ info, findings: [], slowLog: 0 } as unknown as RedisHealth, 'commands')!
    expect(inOrder(list, list.sort).map((r) => r.cells)).toEqual([
      ['EVAL', '25', '4 ms', '112 ms'],
      ['CONFIG GET', '3', '4.7 µs', '<1 ms'],
    ])
  })
  it('knows no list by another name', () => {
    expect(listOf(postgres, 'commands')).toBeUndefined()
    expect(listOf(postgres, undefined)).toBeUndefined()
  })
})

it('quotes the names in what it writes', () => {
  expect(dropIndex({ schema: 'public', name: 'by "day"' })).toBe('drop index concurrently "public"."by ""day"""')
})
