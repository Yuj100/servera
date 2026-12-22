import { bytes, count, duration } from '@/lib/format'
import type { DBResultSet, RedisKey, RedisKeyDetail, RedisValue } from '@/lib/types'
import type { GridColumn, GridRow } from './grid'
import { isObject } from './shell'

/** Text as the hex the server takes a key in: keys are bytes, not text. */
export function textHex(s: string): string {
  return [...new TextEncoder().encode(s)].map((b) => b.toString(16).padStart(2, '0')).join('')
}

const HEX_NAME = /^0x(?:[0-9a-f]{2})+$/

/** A key as the address names it: its text, or 0x and its bytes when it is no text. */
export function keyAddress(k: Pick<RedisKey, 'hex' | 'key'>): string {
  return k.key.text === undefined || HEX_NAME.test(k.key.text) ? `0x${k.hex}` : k.key.text
}

export const addressHex = (address: string): string => (HEX_NAME.test(address) ? address.slice(2) : textHex(address))

/** What was typed into the field as a pattern for SCAN: a part of a name is looked for anywhere in it. */
export function keyPattern(typed: string): string {
  const text = typed.trim()
  if (!text) return '*'
  return /[*?[\]\\]/.test(text) ? text : `*${text}*`
}

const names = new Intl.Collator()

/** By their names, user:2 before user:10. The digits in an id like 0c6ad stand among its letters and count as such. */
export function inOrder(keys: RedisKey[]): RedisKey[] {
  const read = new Map(keys.map((k) => [k, (k.key.text ?? k.hex).replace(/(?<![a-z\d])\d+(?![a-z\d])/gi, (n) => n.padStart(20, '0'))]))
  return [...keys].sort((a, b) => names.compare(read.get(a)!, read.get(b)!))
}

const UNITS = [86_400_000, 3_600_000, 60_000, 1000]

/** How long a key has left, about, in its largest unit; nothing when it stays. */
export function timeLeft(ms: number): string | undefined {
  if (ms < 0) return undefined
  const near = (unit: number) => Math.round(ms / unit) * unit
  // Two hours are two hours a moment after they were set, too.
  const unit = UNITS.find((u, i) => near(UNITS[i + 1] ?? u) >= u)
  return duration(unit ? near(unit) : 0)
}

/** When a key goes; nothing when it stays, or for longer than calendars reach. */
export const goesAt = (ttl: number, readAt: number) => (ttl < 0 || ttl > 1e14 ? undefined : new Date(readAt + ttl).toISOString())

const WORDS: Record<string, [one: string, many: string]> = {
  hash: ['field', 'fields'],
  list: ['item', 'items'],
  set: ['member', 'members'],
  zset: ['member', 'members'],
  stream: ['entry', 'entries'],
}
const TYPES: Record<string, string> = { zset: 'sorted set' }

export const typeWord = (type: string) => TYPES[type] ?? type

/** What a key is, in one line: "hash · 12 fields · 1.2 KB · expires in 3 hr". */
export function keyFacts(d: RedisKeyDetail): string {
  const words = WORDS[d.type]
  const shown = (d.fields ?? d.items ?? d.entries ?? []).length
  const left = timeLeft(d.ttl)
  return [
    typeWord(d.type),
    words && `${count(d.size)} ${d.size === 1 ? words[0] : words[1]}`,
    d.type === 'string' ? bytes(d.size) : d.memory >= 0 && bytes(d.memory),
    d.partial && (words ? `${d.type === 'stream' ? 'newest' : 'first'} ${count(shown)} shown` : `first ${bytes(d.value?.bytes)} shown`),
    left && `expires in ${left}`,
  ]
    .filter(Boolean)
    .join(' · ')
}

/** Bytes that are no text, in words: "PNG image · 24 KB". */
export function bytesWord(v: RedisValue): string {
  const name = v.mime ? { 'image/png': 'PNG image', 'image/jpeg': 'JPEG image', 'image/gif': 'GIF image', 'image/webp': 'WebP image', 'application/gzip': 'gzip archive', 'application/pdf': 'PDF' }[v.mime] : undefined
  return `${name ?? 'Binary'} · ${bytes(v.bytes)}`
}

const NAME = (name: string, end = false): GridColumn => ({ name, kind: end ? 'number' : 'text', end })

/** A key of several values as a table: what the grid shows for each type. */
export function keyTable(d: RedisKeyDetail): { columns: GridColumn[]; rows: GridRow[] } {
  const row = (id: string, values: Array<RedisValue | string | undefined>): GridRow => ({
    id,
    cells: values.map((v) => (typeof v === 'object' ? v.text : v)),
    blank: values.map((v) => (typeof v === 'object' && v.text === undefined ? bytesWord(v) : '')),
  })
  if (d.type === 'hash') return { columns: [NAME('field'), NAME('value')], rows: (d.fields ?? []).map(([f, v], i) => row(String(i), [f, v])) }
  if (d.type === 'zset') return { columns: [NAME('score', true), NAME('member')], rows: (d.fields ?? []).map(([m, s], i) => row(String(i), [s, m])) }
  if (d.type === 'stream') {
    const entries = (d.entries ?? []).map((e) => ({ id: e.id, fields: new Map((e.fields ?? []).map(([f, v]) => [f.text ?? bytesWord(f), v])) }))
    const fields = [...new Set(entries.flatMap((e) => [...e.fields.keys()]))]
    return { columns: [NAME('id'), ...fields.map((f) => NAME(f))], rows: entries.map((e) => row(e.id, [e.id, ...fields.map((f) => e.fields.get(f))])) }
  }
  if (d.type === 'list') return { columns: [NAME('index', true), NAME('value')], rows: (d.items ?? []).map((v, i) => row(String(i), [String(i), v])) }
  return { columns: [NAME('member')], rows: (d.items ?? []).map((v, i) => row(String(i), [v])) }
}

/** A command's reply as rows, when it is a list of values or names with their values. */
export function replyTable(reply: unknown): DBResultSet | undefined {
  const pairs = Array.isArray(reply) ? reply.map((v, i): [string, unknown] => [String(i), v]) : isObject(reply) ? Object.entries(reply) : []
  if (pairs.length === 0 || pairs.some(([, v]) => typeof v === 'object' && v !== null)) return undefined
  return { columns: [Array.isArray(reply) ? 'index' : 'field', 'value'], rows: pairs.map(([k, v]) => [k, v === null ? null : String(v)]), cut: [], truncated: false }
}

export const EXPIRY_UNITS = [
  { value: 'never', label: 'Never', ms: 0 },
  { value: 'seconds', label: 'Seconds', ms: 1000 },
  { value: 'minutes', label: 'Minutes', ms: 60_000 },
  { value: 'hours', label: 'Hours', ms: 3_600_000 },
  { value: 'days', label: 'Days', ms: 86_400_000 },
] as const
export type ExpiryUnit = (typeof EXPIRY_UNITS)[number]['value']
