import { capital, pluralize } from '@/lib/format'

const isJSON = (text: string): boolean => {
  if (!/^\s*(\{[^]*\}|\[[^]*\])\s*$/.test(text)) return false
  try {
    JSON.parse(text)
    return true
  } catch {
    return false
  }
}

/** The JSON object or array a text is, with whole numbers too long for JavaScript kept exact; or undefined. */
export function parseJSON(text: string): unknown {
  if (!isJSON(text)) return undefined
  const exact = (_: string, value: unknown, at?: { source: string }) =>
    typeof value === 'number' && !Number.isSafeInteger(value) && at && /^-?\d+$/.test(at.source) ? BigInt(at.source) : value
  return JSON.parse(text, exact as (key: string, value: unknown) => unknown)
}

/** A JSON object or array with a line for each value, or null. Only the space between changes: 1.0 stays 1.0. */
export function prettyJSON(text: string): string | null {
  if (!isJSON(text)) return null
  let out = ''
  let depth = 0
  const line = () => '\n' + '  '.repeat(depth)
  const parts = tokens(text)
  for (const [i, t] of parts.entries()) {
    if (t === '{' || t === '[') {
      const empty = parts[i + 1] === '}' || parts[i + 1] === ']'
      depth++
      out += empty ? t : t + line()
    } else if (t === '}' || t === ']') {
      depth--
      out += parts[i - 1] === '{' || parts[i - 1] === '[' ? t : line() + t
    } else out += t === ',' ? t + line() : t === ':' ? ': ' : t
  }
  return out
}

/** The same JSON without any space between, to compare two or to write one the way it was. */
export const compactJSON = (text: string): string => tokens(text).join('')

const tokens = (json: string): string[] => json.match(/"(?:[^"\\]|\\.)*"|[{}[\],:]|[^\s{}[\],:"]+/g) ?? []

/** What was typed over a JSON value, as it is written back: on one line when it was on one. */
export function rewriteJSON(was: string, typed: string): string {
  return isJSON(was) && isJSON(typed) && !was.trim().includes('\n') ? compactJSON(typed) : typed
}

const PAST: Record<string, string> = { create: 'created', drop: 'dropped', alter: 'changed', truncate: 'emptied', refresh: 'refreshed' }

/**
 * What a statement did, from the words the database answers with: "UPDATE 3", "CREATE TABLE",
 * "1,200 rows affected". MySQL says that of every statement; of one that is about a table, what was
 * asked tells more.
 */
export function statusWords(status: string | undefined, asked = ''): string {
  const [, verb, n] = /^(INSERT 0|UPDATE|DELETE|MERGE|COPY|SELECT) (\d+)$/.exec(status ?? '') ?? []
  if (verb) return `${pluralize(Number(n), 'row')} ${{ 'INSERT 0': 'added', DELETE: 'deleted', COPY: 'copied', SELECT: 'added' }[verb] ?? 'changed'}`
  const affected = /^([\d,]+) rows? affected$/.exec(status ?? '')?.[1]
  const about = affected && /^\s*(create|drop|alter|truncate)\s+(?:or replace\s+)?(?:unique\s+)?(\w+)/i.exec(asked)
  if (affected && !about) return `${pluralize(Number(affected.replaceAll(',', '')), 'row')} changed`
  const [, did, what] = about || (/^(\w+) ([A-Z ]+)$/.exec(status ?? '') ?? [])
  const past = PAST[did?.toLowerCase()]
  return past ? `${capital(what.toLowerCase())} ${past}` : 'Done'
}

/** Queries run here, newest first, kept per database in this browser. */
export function queryHistory(key: string): string[] {
  try {
    const v = JSON.parse(localStorage.getItem(key) ?? '[]')
    return Array.isArray(v) ? v.filter((x) => typeof x === 'string') : []
  } catch {
    return []
  }
}

export function remember(key: string, query: string) {
  const list = [query, ...queryHistory(key).filter((q) => q !== query)].slice(0, 50)
  localStorage.setItem(key, JSON.stringify(list))
}

/** With a capital at its start, as a sentence has, unless a name stands there: `node2 is offline`. */
export const sentence = (s: string) => (/^[a-z]+(?![\w.-])/.test(s) ? s.charAt(0).toUpperCase() + s.slice(1) : s)
