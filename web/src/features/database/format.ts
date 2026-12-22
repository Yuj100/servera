import { duration } from '@/lib/format'

/** How long until a key expires: "Never", "45 s", "3 hr", "85 days". */
export const ttlText = (ms: number): string => (ms < 0 ? 'Never' : duration(ms))

/** A value's JSON, indented, when the text is a JSON object or array. */
export function prettyJSON(text: string): string | null {
  const t = text.trim()
  if (!(t.startsWith('{') && t.endsWith('}')) && !(t.startsWith('[') && t.endsWith(']'))) return null
  try {
    return JSON.stringify(JSON.parse(t), null, 2)
  } catch {
    return null
  }
}

// Postgres's names and MySQL's (int(11), decimal(10,2), double, bigint unsigned).
const NUMERIC = /^(smallint|integer|bigint|numeric|real|double precision|decimal|money|int|tinyint|mediumint|float|double)\b/

export function isNumericType(type: string | undefined): boolean {
  return !!type && NUMERIC.test(type)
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
  const list = [query, ...queryHistory(key).filter((q) => q !== query)].slice(0, 20)
  localStorage.setItem(key, JSON.stringify(list))
}
