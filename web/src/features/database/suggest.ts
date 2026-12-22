import type { DatabaseEngine, DBTable } from '@/lib/types'
import type { Catalog } from './catalog'

// What the editor offers while a query is written: the database's own names first.

export interface Suggestion {
  label: string
  /** Written after it in grey: its table, or what a command takes. */
  detail?: string
  kind: 'table' | 'column' | 'word'
  /** What is written, when it is not the label: a name in quotes. */
  apply?: string
}

export interface Suggestions {
  /** Where the word that is replaced begins. */
  from: number
  options: Suggestion[]
}

/** Whether what is typed is one of these names as it is written, and no longer one begins with it. */
export function isWhole(typed: string, options: Suggestion[]): boolean {
  const word = typed.toLowerCase()
  const rest = options.filter((o) => o.label.toLowerCase().startsWith(word))
  return rest.length > 0 && rest.every((o) => (o.apply ?? o.label).trim().toLowerCase() === word)
}

const WORDS = (
  'select,from,where,and,or,not,null,is,in,like,between,order by,group by,having,limit,offset,join,left join,inner join,on,as,distinct,case,when,then,else,end,' +
  'union,all,exists,insert into,values,update,set,delete from,returning,create table,create index,alter table,drop table,truncate,with,explain,explain analyze,' +
  'asc,desc,count,sum,avg,min,max,coalesce,lower,upper,now,current_date,interval,cast'
).split(',')
const ONLY_POSTGRES = ['ilike', 'jsonb_agg', 'date_trunc', 'generate_series', 'on conflict do nothing', 'filter']

/** SQL: tables where a table belongs, a table's columns after its name or alias, else all that fits. */
export function suggestSQL(text: string, pos: number, catalog: Catalog | undefined, engine: DatabaseEngine): Suggestions | null {
  const start = statementStart(text, pos)
  if (start === null) return null
  const before = text.slice(start, pos)
  const typed = /(?:([\w$]+|"[^"]+"|`[^`]+`)\.)?([\w$]*)$/.exec(before)!
  const from = pos - typed[2].length
  const names = [...(catalog?.columns.keys() ?? [])]
  const schemas = new Set(names.map((n) => n.slice(0, n.indexOf('.'))))
  const plain = (id: string) => (id.startsWith('public.') || schemas.size === 1 ? id.slice(id.indexOf('.') + 1) : id)
  const quote = (name: string) => (/^[a-z_][a-z0-9_$]*$/.test(name) || (engine === 'mysql' && /^[A-Za-z_][\w$]*$/.test(name)) ? name : engine === 'mysql' ? `\`${name}\`` : `"${name}"`)
  const table = (id: string): Suggestion => ({ label: plain(id), kind: 'table', apply: plain(id).split('.').map(quote).join('.') })
  const column = (name: string, id: string): Suggestion => ({ label: name, detail: plain(id), kind: 'column', apply: quote(name) })
  const used = tablesIn(text.slice(start, statementEnd(text, pos)), names)

  if (typed[1]) {
    const name = typed[1].replace(/["`]/g, '')
    const id = used.get(name.toLowerCase()) ?? names.find((n) => plain(n) === name)
    if (id) return { from, options: catalog!.columns.get(id)!.map((c) => column(c, id)) }
    const inside = names.filter((n) => n.startsWith(`${name}.`))
    return inside.length > 0 ? { from, options: inside.map((n) => ({ label: n.slice(name.length + 1), kind: 'table', apply: quote(n.slice(name.length + 1)) })) } : null
  }
  if (/\b(from|join|into|update|table|truncate|describe|desc)\s+[\w$]*$/i.test(before)) return { from, options: names.map(table) }
  if (!typed[2]) return null

  const seen = new Set<string>()
  const columns: Suggestion[] = []
  for (const id of new Set(used.values()))
    for (const c of catalog!.columns.get(id) ?? []) {
      if (seen.has(c)) continue
      seen.add(c)
      columns.push(column(c, id))
    }
  // As the person writes: SELECT, or select.
  const loud = /^[A-Z]+$/.test(typed[2])
  const words = [...WORDS, ...(engine === 'postgres' ? ONLY_POSTGRES : [])].map((w): Suggestion => ({ label: loud ? w.toUpperCase() : w, kind: 'word' }))
  return { from, options: [...columns, ...names.map(table), ...words] }
}

/** Where the statement around a place begins; null inside a text or a comment. */
function statementStart(text: string, pos: number): number | null {
  let start = 0
  for (let i = 0; i < pos; i++) {
    const c = text[i]
    if (c === "'") {
      const end = text.indexOf("'", i + 1)
      if (end < 0 || end >= pos) return null
      i = end
    } else if (c === '-' && text[i + 1] === '-') {
      const end = text.indexOf('\n', i)
      if (end < 0 || end >= pos) return null
      i = end
    } else if (c === ';') start = i + 1
  }
  return start
}

function statementEnd(text: string, pos: number): number {
  const end = text.indexOf(';', pos)
  return end < 0 ? text.length : end
}

/** The tables a statement speaks of, by the names they go by in it. */
function tablesIn(statement: string, names: string[]): Map<string, string> {
  const used = new Map<string, string>()
  for (const m of statement.matchAll(/\b(?:from|join|update|into|,)\s+((?:[\w$]+|"[^"]+"|`[^`]+`)(?:\.(?:[\w$]+|"[^"]+"|`[^`]+`))?)(?:\s+(?:as\s+)?([\w$]+))?/gi)) {
    const name = m[1].replace(/["`]/g, '')
    const id = names.find((n) => n === name || n === `public.${name}`) ?? names.find((n) => n.endsWith(`.${name}`))
    if (!id) continue
    used.set(name.toLowerCase().split('.').at(-1)!, id)
    if (m[2] && !/^(where|join|left|right|inner|outer|full|cross|on|using|set|order|group|limit|values|returning|union|having|as)$/i.test(m[2])) used.set(m[2].toLowerCase(), id)
  }
  return used
}

const COLLECTION = ['find()', 'findOne()', 'aggregate([])', 'countDocuments()', 'distinct()', 'getIndexes()', 'stats()', 'insertOne()', 'insertMany([])', 'updateOne()', 'updateMany()', 'replaceOne()', 'deleteOne()', 'deleteMany()', 'createIndex()', 'dropIndex()']
const CURSOR = ['sort()', 'limit()', 'skip()', 'project()', 'explain()', 'count()']

/** mongosh: a database's collections after `db.`, then what can be done with one. */
export function suggestMongo(text: string, pos: number, tables: DBTable[] | undefined, database: string): Suggestions | null {
  const typed = /\bdb\.([\w$]+\.|[\w$]+\.find(?:One)?\([^()]*\)\.)?([\w$]*)$/.exec(text.slice(0, pos))
  if (!typed) return null
  const from = pos - typed[2].length
  if (typed[1]) return { from, options: (typed[1].includes('(') ? CURSOR : COLLECTION).map((m) => ({ label: m, kind: 'word' })) }
  const names = (tables ?? []).filter((t) => t.schema === database).map((t) => t.name)
  return {
    from,
    options: [
      ...names.map((n): Suggestion => ({ label: n, kind: 'table', apply: /^[\w$]+$/.test(n) ? n : `getCollection(${JSON.stringify(n)})` })),
      ...['getCollectionNames()', 'stats()', 'currentOp()'].map((label): Suggestion => ({ label, kind: 'word' })),
    ],
  }
}

const COMMANDS: Record<string, string> = {
  GET: 'key', SET: 'key value', SETEX: 'key seconds value', SETNX: 'key value', MGET: 'key …', MSET: 'key value …', GETDEL: 'key', INCR: 'key', INCRBY: 'key amount', DECR: 'key', APPEND: 'key value', STRLEN: 'key',
  KEYS: 'pattern', SCAN: 'cursor MATCH pattern COUNT n', EXISTS: 'key …', TYPE: 'key', DEL: 'key …', UNLINK: 'key …', RENAME: 'key newkey', EXPIRE: 'key seconds', TTL: 'key', PERSIST: 'key', RANDOMKEY: '', DBSIZE: '',
  HGET: 'key field', HGETALL: 'key', HSET: 'key field value …', HDEL: 'key field …', HKEYS: 'key', HVALS: 'key', HLEN: 'key', HINCRBY: 'key field amount', HEXISTS: 'key field',
  LRANGE: 'key start stop', LLEN: 'key', LPUSH: 'key element …', RPUSH: 'key element …', LPOP: 'key', RPOP: 'key', LINDEX: 'key index', LREM: 'key count element', LTRIM: 'key start stop',
  SMEMBERS: 'key', SCARD: 'key', SADD: 'key member …', SREM: 'key member …', SISMEMBER: 'key member',
  ZRANGE: 'key start stop WITHSCORES', ZREVRANGE: 'key start stop WITHSCORES', ZSCORE: 'key member', ZCARD: 'key', ZADD: 'key score member …', ZREM: 'key member …', ZRANK: 'key member', ZCOUNT: 'key min max',
  XRANGE: 'key - + COUNT n', XREVRANGE: 'key + - COUNT n', XLEN: 'key', XADD: 'key * field value …', XINFO: 'STREAM key', XDEL: 'key id …',
  INFO: 'section', MEMORY: 'USAGE key', OBJECT: 'ENCODING key', SLOWLOG: 'GET count', CLIENT: 'LIST', CONFIG: 'GET parameter', LASTSAVE: '', PUBSUB: 'CHANNELS', FLUSHDB: '', PING: '', TIME: '',
}

/** Redis: a command at the start of the line, with what it takes. */
export function suggestRedis(text: string, pos: number): Suggestions | null {
  const typed = /^\s*(\w+)$/.exec(text.slice(0, pos))
  if (!typed) return null
  return { from: pos - typed[1].length, options: Object.entries(COMMANDS).map(([label, detail]) => ({ label, detail, kind: 'word', apply: detail ? `${label} ` : label })) }
}
