import type { LogRecord } from '@/lib/types'

/*
 * The search of the logs, on this side of the server (docs/guides/logs.md): words, "phrases" and
 * @field:value, all of which must fit; OR between two ways, - before what must not be.
 */

/** What stands between spaces, a phrase in quotes counting as one. */
export function tokens(q: string): string[] {
  return q.match(/(?:[^\s"]|"[^"]*"?)+/g) ?? []
}

/** The words a search looks for in the messages, to mark them where they are. */
export function wordsIn(q: string): string[] {
  const words = tokens(q)
    .filter((t) => !/^-?@/.test(t) && !/^-./.test(t) && !/^(AND|OR)$/i.test(t))
    .flatMap((t) => t.replaceAll('"', '').split('*'))
    .filter(Boolean)
  // The longest first: "timeouts" before "time", or only the beginning would be marked.
  return [...new Set(words)].sort((a, b) => b.length - a.length)
}

/** A value as a filter can hold it: the start of a long one, * where a quote stands or a line ends. */
export function filterFor(name: string, value: string, not = false): string {
  let v = value.replace(/["\n\r]+/g, '*')
  if (v.length > 80) v = `${v.slice(0, 80)}*`
  return `${not ? '-' : ''}@${name}:${/[\s]/.test(v) ? `"${v}"` : v}`
}

/** The search with one more condition; between the ways of an OR it belongs to each of them. */
export function narrowed(q: string, filter: string): string {
  const ways: string[][] = [[]]
  for (const t of tokens(q)) {
    if (/^OR$/i.test(t)) ways.push([])
    else ways[ways.length - 1].push(t)
  }
  return ways
    .filter((w, i) => w.length || i === 0)
    .map((w) => (w.includes(filter) ? w : [...w, filter]).join(' '))
    .join(' OR ')
}

export interface Suggestion {
  text: string
  /** Complete as it stands: choosing it searches. A tag without its value goes on to its values. */
  whole: boolean
}

/** What a search can name. It is asked for only once suggestions show. */
export interface Vocabulary {
  /** Left empty where there is one service only. */
  services: string[]
  /** Fields of recent structured lines. */
  fields: () => string[]
  /** The values a field, or a tag, was seen with. */
  valuesOf: (name: string) => string[]
}

/** The fields of some lines. */
export function fieldsIn(lines: LogRecord[]): string[] {
  return [...new Set(lines.flatMap((l) => Object.keys(l.attributes ?? {})))].sort()
}

/** The values a field, or a tag, has in some lines, the ones used last first. */
export function valuesIn(lines: LogRecord[], name: string): string[] {
  const seen = new Set<string>()
  for (let i = lines.length - 1; i >= 0 && seen.size < 50; i--) {
    const l = lines[i]
    const v = name === 'deployment' ? l.deploymentId : name === 'replica' ? l.replica : name === 'stream' ? l.stream : l.attributes?.[name]
    if ((typeof v === 'string' && v && v.length <= 200) || typeof v === 'number' || typeof v === 'boolean') seen.add(String(v))
  }
  return [...seen]
}

const LEVELS = ['error', 'warn', 'info', 'debug']
const TAGS = ['service', 'level', 'deployment', 'replica']

/** The word at the end of the field, which is the one being written. */
export function lastWord(text: string): string {
  return /(?:[^\s"]|"[^"]*"?)*$/.exec(text)?.[0] ?? ''
}

const starts = (a: string, b: string) => a.toLowerCase().startsWith(b.toLowerCase())
const valuesFor = (name: string, v: Vocabulary) => (name === 'service' ? v.services : name === 'level' ? LEVELS : v.valuesOf(name))

/** Whether a search can be tried as it stands, or its last word is still being written: a tag, or the beginning of a value it has. */
export function readable(text: string, v?: Vocabulary): boolean {
  const w = lastWord(text)
  if ((w.match(/"/g)?.length ?? 0) % 2) return false
  if (/^-?@[^:]*:?$/.test(w) || w === '-') return false
  const [, name, value = ''] = /^-?@([^:]*):(.+)$/.exec(w) ?? []
  if (!v || !name) return true
  const part = value.replaceAll('"', '')
  const known = valuesFor(name, v)
  return known.includes(part) || !known.some((x) => starts(x, part))
}

export function suggestions(text: string, v: Vocabulary): Suggestion[] {
  const word = lastWord(text)
  const not = word.startsWith('-') ? '-' : ''
  const bare = word.slice(not.length)
  const fields = v.fields().filter((f) => !TAGS.includes(f))
  const tags = TAGS.filter((t) => t !== 'service' || v.services.length > 0)
  const tag = (t: string): Suggestion => ({ text: `${not}@${t}:`, whole: false })

  if (bare.startsWith('@')) {
    const colon = bare.indexOf(':')
    if (colon > 0) {
      const name = bare.slice(1, colon)
      const part = bare.slice(colon + 1).replaceAll('"', '')
      return valuesFor(name, v)
        .filter((x) => starts(x, part) && x !== part)
        .slice(0, 50)
        .map((x) => ({ text: filterFor(name, x, !!not), whole: true }))
    }
    return [...tags, ...fields].filter((t) => starts(t, bare.slice(1))).map(tag)
  }
  if (!bare) return [...(text.trim() ? [] : [{ text: '@level:error', whole: true }]), ...[...tags, ...fields].map(tag)]
  if (bare.length < 2 || bare.includes('"')) return []
  // A plain word may be the name of something: the search it probably means, below the one it is.
  return [
    ...LEVELS.filter((l) => starts(l, bare)).map((l) => ({ text: filterFor('level', l, !!not), whole: true })),
    ...v.services.filter((s) => starts(s, bare)).map((s) => ({ text: filterFor('service', s, !!not), whole: true })),
    ...fields.filter((f) => starts(f, bare)).map(tag),
  ].slice(0, 6)
}

/** The text of the field once a suggestion is taken in place of the word being written. */
export function taken(text: string, s: Suggestion): string {
  return text.slice(0, text.length - lastWord(text).length) + s.text + (s.whole ? ' ' : '')
}
