import { bytes } from '@/lib/format'
import type { DBFilter, MongoDocument } from '@/lib/types'
import type { Kind } from './columns'
import type { Sort } from './filters'
import type { GridColumn, GridRow } from './grid'
import { isObject, shellLine, wrapperParts } from './shell'

// MongoDB's documents as the grid shows them, and the conditions its headers write into the filter.

const WRAPPED: Record<string, string> = {
  $oid: 'objectId',
  $date: 'date',
  $numberDecimal: 'decimal',
  $numberLong: 'long',
  $binary: 'binData',
  $uuid: 'uuid',
  $regularExpression: 'regex',
  $timestamp: 'timestamp',
}

/** What MongoDB calls the type of a value. */
export function bsonType(v: unknown): string {
  if (v === null || v === undefined) return 'null'
  if (typeof v === 'number') return Number.isInteger(v) ? 'int' : 'double'
  if (typeof v === 'boolean') return 'bool'
  if (Array.isArray(v)) return 'array'
  if (isObject(v)) return (wrapperParts(v) && WRAPPED[Object.keys(v)[0]]) || 'object'
  return 'string'
}

const NUMBERS = new Set(['int', 'long', 'double', 'decimal'])

export function kindOfBson(type: string): Kind {
  if (NUMBERS.has(type)) return 'number'
  if (type === 'bool') return 'boolean'
  if (type === 'date') return 'time'
  if (type === 'string') return 'text'
  return type === 'object' || type === 'array' ? 'json' : 'other'
}

/** A value as one pastes it: an ObjectId's hex, a date's time, a text as it is, the rest in the shell's notation. */
export function plainValue(v: unknown): string {
  if (typeof v === 'string') return v
  if (isObject(v)) {
    const [key] = Object.keys(v)
    if (['$oid', '$numberDecimal', '$numberLong', '$uuid'].includes(key) || (key === '$date' && typeof v[key] === 'string')) return String(v[key])
  }
  return shellLine(v)
}

/** A document over the server's limit comes as its _id and its size. */
export const tooLarge = (d: MongoDocument): number | undefined => (typeof d.$serveraTooLarge === 'number' ? d.$serveraTooLarge : undefined)

export const docId = (d: MongoDocument): string => JSON.stringify(d._id)

/** The fields of these documents as columns, in the order they first appear, and the documents as rows. */
export function documentTable(docs: MongoDocument[]): { columns: GridColumn[]; rows: GridRow[] } {
  const types = new Map<string, string>()
  for (const d of docs) {
    for (const [name, v] of Object.entries(d)) {
      if (name === '$serveraTooLarge') continue
      const type = bsonType(v)
      const known = types.get(name)
      if (known === undefined || known === 'null') types.set(name, type)
      else if (type !== 'null' && known !== type) types.set(name, NUMBERS.has(known) && NUMBERS.has(type) ? 'double' : 'mixed')
    }
  }
  const names = [...types.keys()]
  return {
    columns: names.map((name) => {
      const type = types.get(name)!
      const kind = kindOfBson(type)
      return { name, type, kind, end: kind === 'number' }
    }),
    rows: docs.map((d) => {
      const size = tooLarge(d)
      return {
        id: docId(d),
        cells: names.map((n) => (d[n] === undefined || d[n] === null ? undefined : plainValue(d[n]))),
        blank: names.map((n, i) => (d[n] === null ? 'null' : i === 1 && size !== undefined ? bytes(size) : '')),
      }
    }),
  }
}

// ---- the filter ------------------------------------------------------------------------------------

/** What was typed, as a filter: the braces may be left out, and an ObjectId alone looks for its document. */
export function readFilter(typed: string): string {
  const text = typed.trim()
  if (/^[0-9a-f]{24}$/i.test(text)) return `{ _id: ObjectId("${text}") }`
  return text === '' || text === '{}' || text.startsWith('{') ? text.replace(/^\{\s*\}$/, '') : `{ ${text} }`
}

/** A text from a form as a value of the field's type, in the shell's notation. */
function literal(text: string, type: string): string {
  if (NUMBERS.has(type) || type === 'mixed') {
    if (/^-?\d+$/.test(text) && !Number.isSafeInteger(Number(text))) return `NumberLong("${text}")`
    if (/^-?(\d+|\d*\.\d+)$/.test(text)) return text
  }
  if (type === 'bool' && /^(true|false)$/.test(text)) return text
  if (type === 'date' && !Number.isNaN(Date.parse(text))) return `ISODate(${JSON.stringify(new Date(text).toISOString())})`
  if (type === 'objectId' && /^[0-9a-f]{24}$/i.test(text)) return `ObjectId("${text}")`
  if (type === 'uuid') return `UUID(${JSON.stringify(text)})`
  return JSON.stringify(text)
}

/** One condition on a field of this type: `{ $gt: 5 }`. */
export function condition(f: DBFilter, type: string): string {
  const v = f.v ?? ''
  switch (f.op) {
    case 'eq':
      return literal(v, type)
    case 'neq':
      return `{ $ne: ${literal(v, type)} }`
    case 'gt':
      return `{ $gt: ${literal(v, type)} }`
    case 'lt':
      return `{ $lt: ${literal(v, type)} }`
    case 'contains':
      return `/${v.replace(/[.*+?^${}()|[\]\\/]/g, '\\$&')}/i`
    case 'null':
      return 'null'
    case 'notnull':
      return '{ $ne: null }'
  }
}

/** The filter with this condition too. A field has one: another takes its place, but more than and less than go together. */
export function withCondition(filter: string, field: string, value: string): string {
  const name = /^[A-Za-z_$][\w$]*$/.test(field) ? field : JSON.stringify(field)
  const pairs = pairsOf(filter)
  if (!pairs) return `{ $and: [${filter.trim()}, { ${name}: ${value} }] }`
  const at = pairs.findIndex((p) => p.name === field)
  if (at < 0) return `{ ${[...pairs.map((p) => p.text), `${name}: ${value}`].join(', ')} }`
  const old = pairsOf(pairs[at].value)
  const next = pairsOf(value)
  const ranges = (all: typeof old) => !!all?.length && all.every((p) => /^\$[gl]te?$/.test(p.name))
  const both = ranges(old) && ranges(next) ? `{ ${[...old!.filter((p) => !next!.some((n) => n.name.slice(0, 3) === p.name.slice(0, 3))), ...next!].map((p) => p.text).join(', ')} }` : value
  return `{ ${pairs.map((p, i) => (i === at ? `${name}: ${both}` : p.text)).join(', ')} }`
}

/** The pairs of an object as it is written, or undefined when it is not one that can be read here. */
function pairsOf(text: string): Array<{ name: string; value: string; text: string }> | undefined {
  const s = text.trim()
  if (s === '') return []
  if (!s.startsWith('{') || !s.endsWith('}')) return undefined
  const parts: string[] = []
  let depth = 0
  let from = 1
  for (let i = 0; i < s.length; i++) {
    const c = s[i]
    if (c === '"' || c === "'" || (c === '/' && /[:,([]\s*$/.test(s.slice(0, i)))) {
      for (i++; i < s.length && s[i] !== c; i++) if (s[i] === '\\') i++
    } else if ('{[('.includes(c)) depth++
    else if ('}])'.includes(c)) {
      depth--
      if (depth === 0 && i < s.length - 1) return undefined
    }
    if ((c === ',' && depth === 1) || (depth === 0 && i === s.length - 1)) {
      parts.push(s.slice(from, i).trim())
      from = i + 1
    }
  }
  const pairs = parts.filter(Boolean).map((p) => {
    const m = /^(?:([\w$]+)|"((?:[^"\\]|\\.)*)"|'((?:[^'\\]|\\.)*)')\s*:\s*([^]+)$/.exec(p)
    return m && { name: m[1] ?? m[2] ?? m[3], value: m[4], text: p }
  })
  return pairs.every((p) => p !== null) ? pairs : undefined
}

/** The order a header shows, when it is by one field. */
export function readSort(text: string): Sort | undefined {
  const [pair, more] = pairsOf(text) ?? []
  return pair && !more && /^-?1$/.test(pair.value) ? { column: pair.name, desc: pair.value === '-1' } : undefined
}

/** An order as it may be typed: `created`, `-created`, or the whole expression. */
export function readOrder(typed: string): string {
  const text = typed.trim()
  const one = /^(-?)([\w$.]+)$/.exec(text)
  if (one) return writeSort({ column: one[2], desc: one[1] === '-' })
  return text === '' || text.startsWith('{') ? text.replace(/^\{\s*\}$/, '') : `{ ${text} }`
}

export const writeSort = (s: Sort | undefined): string => (s ? `{ ${/^[A-Za-z_$][\w$]*$/.test(s.column) ? s.column : JSON.stringify(s.column)}: ${s.desc ? -1 : 1} }` : '')
