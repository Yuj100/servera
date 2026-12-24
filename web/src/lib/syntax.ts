// Code told apart by its parts, so the dashboard can colour it where it is written and where it is
// shown. Each language is read closely enough for a field or a snippet: nothing here is checked, and
// the parts always add up to the text they were read from.
import { splitReferences } from './references'

export type Lang =
  | 'shell'
  | 'json'
  | 'yaml'
  | 'env'
  | 'headers'
  /** Headers side by side, a comma between them, as a list of changes shows them. */
  | 'header-list'
  | 'sql'
  /** A document or a filter as mongosh writes it. */
  | 'mongo'
  | 'xml'
  | 'markdown'
  /** One value: an address, a number, JSON, or just text. */
  | 'value'
  /** What a program or a server printed: JSON in it is read, the rest is text. */
  | 'output'
  /** No code: nothing in it is coloured but references. */
  | 'text'

export type Kind = 'key' | 'string' | 'number' | 'literal' | 'comment' | 'punct' | 'variable' | 'reference'

export interface Token {
  text: string
  /** None for text that is only text. */
  kind?: Kind
}

/** Longer than this it is shown as it is: nobody reads colours in it, and each letter typed would wait for them. */
const MOST = 60_000

/** The parts of a text, in order. */
export function tokens(text: string, lang: Lang): Token[] {
  if (text.length > MOST) return [{ text }]
  const read = langs[lang]
  // A ${{reference}} is one part wherever it stands: the language reads over it, and it is put back.
  const refs = splitReferences(text).filter((p) => p.ref)
  if (refs.length === 0) return joined(read(text))
  let masked = ''
  for (const r of refs) masked += text.slice(masked.length, r.at) + '\uE000'.repeat(r.text.length)
  masked += text.slice(masked.length)
  const out: Token[] = []
  let at = 0 // how far it is put out
  let end = 0
  for (const t of read(masked)) {
    end += t.text.length
    while (at < end) {
      const r = refs[0]
      const to = r ? Math.min(r.at, end) : end
      if (to > at) out.push({ text: text.slice(at, to), kind: t.kind })
      at = to
      if (r?.at !== at || at >= end) continue
      out.push({ text: r.text, kind: 'reference' })
      at += r.text.length
      refs.shift()
    }
  }
  return joined(out)
}

/** The same, each with the place where it begins. */
export function placed(text: string, lang: Lang): Array<Token & { at: number }> {
  let end = 0
  return tokens(text, lang).map((t) => ({ ...t, at: (end += t.text.length) - t.text.length }))
}

/** Neighbours of one kind are one part. */
function joined(all: Token[]): Token[] {
  const out: Token[] = []
  for (const t of all) {
    const last = out.at(-1)
    if (!t.text) continue
    if (last && last.kind === t.kind && t.kind !== 'reference') out[out.length - 1] = { text: last.text + t.text, kind: t.kind }
    else out.push(t)
  }
  return out
}

/** Reads by a pattern whose groups are kinds, in the order given; what it leaves out is text. */
function by(pattern: RegExp, kinds: Array<Kind | undefined | ((text: string) => Token[])>) {
  return (text: string): Token[] => {
    const out: Token[] = []
    let last = 0
    for (const m of text.matchAll(pattern)) {
      if (m.index > last) out.push({ text: text.slice(last, m.index) })
      last = m.index + m[0].length
      const n = m.slice(1).findIndex((g) => g !== undefined)
      const kind = kinds[n]
      if (typeof kind === 'function') out.push(...kind(m[0]))
      else out.push({ text: m[0], kind })
    }
    if (last < text.length) out.push({ text: text.slice(last) })
    return out
  }
}

const eachLine = (read: (line: string) => Token[]) => (text: string) =>
  text.split('\n').flatMap((line, i) => (i ? [{ text: '\n' }, ...read(line)] : read(line)))

/** A string whose ${VARIABLES} are filled in. */
const filled = by(/(\$\{[^}]*\}?)/g, ['variable'])
const stringWith = (text: string): Token[] => filled(text).map((t) => (t.kind ? t : { text: t.text, kind: 'string' }))

// ---- JSON ------------------------------------------------------------------------------------------

const json = by(/("(?:[^"\\\n]|\\.)*"(?=\s*:))|("(?:[^"\\\n]|\\.)*"?)|(-?\b\d+(?:\.\d+)?(?:[eE][+-]?\d+)?\b)|\b(true|false|null)\b|([{}[\],:])/g, ['key', 'string', 'number', 'literal', 'punct'])

const mongo = by(
  /((?:"[^"\n]*"|'[^'\n]*'|(?<![\w$.])[\w$.]+)(?=\s*:))|("(?:[^"\\\n]|\\.)*"?|'(?:[^'\\\n]|\\.)*'?|\/(?<=[:,[(]\s*\/)(?:[^/\\\n]|\\.)+\/\w*)|(-?\b\d+(?:\.\d+)?(?:[eE][+-]?\d+)?\b)|\b(true|false|null|undefined|[A-Z]\w*(?=\())|([{}[\](),:])/g,
  ['key', 'string', 'number', 'literal', 'punct'],
)

/** Whether it is written as JSON, as far as it goes: a line that begins with [time] is not. */
export const looksJSON = (text: string) => /^\s*(?:\{\s*(?:"|\}|$)|\[\s*(?:["{[\]]|-?\d+(?:\.\d+)?\s*[,\]]|(?:true|false|null)\b|$))/.test(text)
const looksXML = (text: string) => /^\s*<(?:[A-Za-z][\w:.-]*[\s/>]|[?!])/.test(text)

// ---- a value ---------------------------------------------------------------------------------------

const ADDRESS = /^([a-z][a-z0-9+.-]*)(:\/\/)([^/?#\s]*)([^?#\s]*)(\?[^#\s]*)?(#\S*)?$/i
const queryOf = by(/((?<=[?&])[^?&=]+(?==))|([?&=])/g, ['literal', 'punct'])

function address(text: string): Token[] | null {
  // One that begins with a reference: ${{Postgres.DATABASE_URL}}?sslmode=require.
  const after = /^(\uE000[^?#\s]*)(\?[^#\s]*)$/.exec(text)
  if (after) return [{ text: after[1] }, ...queryOf(after[2])]
  const m = ADDRESS.exec(text)
  if (!m) return null
  const [, scheme, slashes, host, path, query = '', hash = ''] = m
  const port = /:\d+$/.exec(host)?.[0] ?? ''
  return [
    { text: scheme, kind: 'key' },
    { text: slashes, kind: 'punct' },
    { text: host.slice(0, host.length - port.length) },
    { text: port.slice(0, 1), kind: 'punct' },
    { text: port.slice(1), kind: 'number' },
    { text: path },
    ...queryOf(query),
    { text: hash, kind: 'comment' },
  ]
}

/** The middle of a long JSON text, from the "…" it was cut at: that may have been within a string. */
function middle(text: string): Token[] | null {
  const m = /^…([^"]*"(?=\s*(?:[,:}\]]|$)))?([^]*)$/.exec(text)
  if (!m || !/"\s*:/.test(text)) return null
  return [{ text: '…' }, ...(m[1] ? [{ text: m[1], kind: 'string' as const }] : []), ...json(m[2])]
}

function value(text: string): Token[] {
  const cut = middle(text)
  if (cut) return cut
  if (looksJSON(text)) return json(text)
  if (looksXML(text)) return xml(text)
  const inner = text.trim()
  const from = text.indexOf(inner)
  const read: Token[] = /^-?\d+(?:\.\d+)?$/.test(inner)
    ? [{ text: inner, kind: 'number' }]
    : /^(?:true|false|null)$/i.test(inner)
      ? [{ text: inner, kind: 'literal' }]
      : (address(inner) ?? [{ text: inner }])
  return [{ text: text.slice(0, from) }, ...read, { text: text.slice(from + inner.length) }]
}

// ---- .env ------------------------------------------------------------------------------------------

/** The lines of a .env file; a value in quotes may go on over several. */
function env(text: string): Token[] {
  const out: Token[] = []
  const line = /(^[ \t]*#.*$)|(^[ \t]*)(export[^\S\n]+)?([^\s=#:]+)([^\S\n]*(?:=|:(?=\s))(?:[^\S\n]*(?!#|[^\S\n]))?)("(?:[^"\\]|\\[^])*"|'[^']*'|`[^`]*`|(?:(?![^\S\n]#).)*)/gm
  let last = 0
  for (const m of text.matchAll(line)) {
    if (m.index > last) out.push(...rest(text.slice(last, m.index)))
    last = m.index + m[0].length
    const [, note, indent, word, name, is, what] = m
    if (note !== undefined) out.push({ text: note, kind: 'comment' })
    else out.push({ text: indent }, { text: word ?? '', kind: 'literal' }, { text: name, kind: 'key' }, { text: is, kind: 'punct' }, ...(/^["'`]/.test(what) ? quoted(what) : value(what)))
  }
  out.push(...rest(text.slice(last)))
  return out
}
/** JSON stands in quotes there, to keep its own. */
function quoted(text: string): Token[] {
  const inner = text.slice(1, -1)
  if (text.startsWith('"') || !looksJSON(inner)) return [{ text, kind: 'string' }]
  return [{ text: text[0], kind: 'punct' }, ...json(inner), { text: text.slice(-1), kind: 'punct' }]
}

/** What follows a value on its line: a comment. */
const rest = by(/([^\S\n]#.*)/g, ['comment'])

// ---- a shell command -------------------------------------------------------------------------------

/** Options that take the next word, of what stands before a command. */
const TAKES: Record<string, RegExp> = { sudo: /^-[ughpCDRT]$/, env: /^-[uC]$/, exec: /^-a$/, time: /^-[fo]$/ }
// A line that goes on with a \ is only space.
const word = /((?:\s|\\\r?\n)+)|(#.*)|('[^']*'?|"(?:[^"\\]|\\[^])*"?)|(\|\||&&|[|;&<>()]+)|(\$\{[^}]*\}?|\$\w+|\$\([^)]*\)?)|((?:[^\s'"|;&<>()$\\]|\\[^]|\$(?![\w{(]))+)/g

function shell(text: string): Token[] {
  const out: Token[] = []
  // Where a command begins: at the start, after an operator or a line's end, and after what stands before one.
  let begins = true
  let apart = true
  let led = '' // sudo and the like, while the command after it has not come
  let taken = false // the next word belongs to an option of that
  let last = 0
  for (const m of text.matchAll(word)) {
    if (m.index > last) out.push({ text: text.slice(last, m.index) })
    last = m.index + m[0].length
    const [whole, space, note, quoted, operator, variable] = m
    if (space !== undefined) {
      out.push({ text: whole })
      if (whole.replace(/\\\r?\n/g, '').includes('\n')) {
        begins = true
        led = ''
        taken = false
      }
      apart = true
      continue
    }
    const free = apart && begins && !taken
    let next: boolean = apart && taken // the command comes after it
    if (apart) taken = false
    if (note !== undefined && apart) out.push({ text: whole, kind: 'comment' })
    else if (quoted !== undefined) out.push(...(whole.startsWith('"') ? stringWith(whole) : [{ text: whole, kind: 'string' as const }]))
    else if (operator !== undefined) {
      out.push({ text: whole, kind: 'punct' })
      begins = !/[<>]&?$/.test(whole)
      led = ''
      taken = false
      apart = true
      continue
    } else if (variable !== undefined) out.push({ text: whole, kind: 'variable' })
    else if (free && /^\w+=/.test(whole)) {
      const at = whole.indexOf('=')
      out.push({ text: whole.slice(0, at), kind: 'literal' }, { text: '=', kind: 'punct' }, ...value(whole.slice(at + 1)))
      apart = false
      continue // the command comes after it
    } else if (free && !whole.startsWith('-')) {
      out.push({ text: whole, kind: 'key' })
      begins = /^(?:sudo|exec|env|export|time|nohup|then|do|else|if|while)$/.test(whole)
      led = begins ? whole : ''
      apart = false
      continue
    } else if (apart && /^--?[A-Za-z]/.test(whole)) {
      const at = whole.indexOf('=')
      out.push({ text: at < 0 ? whole : whole.slice(0, at), kind: 'literal' })
      if (at >= 0) out.push({ text: '=', kind: 'punct' }, ...value(whole.slice(at + 1)))
      if (free && led) next = true
      taken = next && !!TAKES[led]?.test(whole)
    } else out.push(...(apart ? value(whole) : [{ text: whole }]))
    // A word that goes on, as in a"b", changes nothing about what comes.
    if (apart) begins = next
    apart = false
  }
  return [...out, { text: text.slice(last) }]
}

// ---- the others ------------------------------------------------------------------------------------

const header = (line: string): Token[] => {
  const m = /^(\s*[^\s:]+)(\s*:)([^]*)$/.exec(line)
  return m ? [{ text: m[1], kind: 'key' }, { text: m[2], kind: 'punct' }, ...value(m[3])] : [{ text: line }]
}
const headers = eachLine(header)
const headerList = (text: string) =>
  text.split(/(?<=, )(?=[\w-]+: )/).flatMap((one): Token[] => (one.endsWith(', ') ? [...header(one.slice(0, -2)), { text: ', ', kind: 'punct' }] : header(one)))

const sql = by(
  /(--.*|\/\*[^]*?(?:\*\/|$))|('(?:[^']|'')*'?|"[^"]*"?|`[^`]*`?)|\b(\d+(?:\.\d+)?)\b|\b(true|false|null)\b|\b(select|from|where|and|or|not|in|is|as|on|join|left|right|inner|outer|full|cross|lateral|group|order|by|having|limit|offset|union|all|distinct|insert|into|values|update|set|delete|create|alter|drop|table|index|view|if|exists|primary|foreign|key|references|unique|default|returning|with|recursive|case|when|then|else|end|like|ilike|between|asc|desc|begin|commit|rollback|explain|analyze|vacuum|using|over|partition|for|do|nothing|conflict|show|grant|revoke|to|cascade|constraint|add|column|truncate|copy|interval)\b|((?:[(),;=<>*+%|!]|-(?!-)|\/(?!\*))+)/gi,
  ['comment', 'string', 'number', 'literal', 'key', 'punct'],
)

const xml = by(/(<!--[^]*?(?:-->|$))|(<[?!][^>]*>?)|(<\/?[\w:.-]+|\/?>)|((?<![\w:.-])[\w:.-]+(?==["']))|((?<==)(?:"[^"<>]*"|'[^'<>]*'))/g, ['comment', 'comment', 'key', 'literal', 'string'])

const inline = by(/(`[^`]+`)|(https?:\/\/[^\s`)]+)/g, ['string', 'number'])
const markdown = eachLine((line) => {
  if (/^#{1,6}\s/.test(line)) return [{ text: line, kind: 'key' }]
  const point = /^\s*(?:[-*]|\d+\.)\s/.exec(line)?.[0] ?? ''
  return [{ text: point, kind: 'punct' }, ...inline(line.slice(point.length))]
})

/** A line that is JSON, or a line of JSON spread over several. */
const outputLine = (line: string): Token[] => (looksJSON(line) || /^\s*(?:"(?:[^"\\]|\\.)*"\s*(?::.*|,)?|[}\]],?)\s*$/.test(line) ? json(line) : [{ text: line }])
const output = (text: string): Token[] => (looksXML(text) ? xml(text) : eachLine(outputLine)(text))

// ---- YAML ------------------------------------------------------------------------------------------

const yamlKey = /^((?:"[^"]*"|'[^']*'|[^\s#'"\-[\]{},](?:[^:#]*[^\s:#])?|-(?=\S)(?:[^:#]*[^\s:#])?))(\s*)(:)(?=\s|$)/
/** A value in quotes, or a list or map on one line: quotes, & and * mean something where one begins. */
const yamlFlow = by(
  /(\s#[^\n]*$)|(?:^|(?<=[\s,[{:]))("(?:[^"\\]|\\.)*"?|'(?:[^']|'')*'?)|(\$\{[^}]*\}?)|(?:^|(?<=[\s,[{:]))([&*][\w.-]+)|(?:^|(?<=[\s,[{]))(-?\d+(?:\.\d+)?(?=[\s,\]}]|$))|(?:^|(?<=[\s,[{]))(true|false|null|yes|no|on|off|~)(?=[\s,\]}]|$)|([[\]{},])/gi,
  ['comment', stringWith, 'variable', 'literal', 'number', 'literal', 'punct'],
)

/** What stands after a key or a dash. Without quotes it is one value up to a comment, whatever is in it. */
function yamlValue(text: string): Token[] {
  // An &anchor, an *alias or a !tag before it.
  const name = /^(?:\s*(?:[&*][^\s,[\]{}]+|!\S*)(?=\s|$))+/.exec(text)?.[0] ?? ''
  text = text.slice(name.length)
  const led: Token[] = [{ text: name, kind: 'literal' }]
  if (/^\s*["'[{]/.test(text)) return [...led, ...yamlFlow(text)]
  const note = text.search(/\s#/)
  const plain = note < 0 ? text : text.slice(0, note)
  const one = plain.trim()
  const kind = /^-?\d+(?:\.\d+)?$/.test(one) ? 'number' : /^(?:true|false|null|yes|no|on|off|~)$/i.test(one) ? 'literal' : undefined
  return [...led, ...(kind ? [{ text: plain, kind } as Token] : filled(plain)), { text: note < 0 ? '' : text.slice(note), kind: 'comment' }]
}

const yaml = eachLine((line) => {
  const indent = /^\s*/.exec(line)![0]
  let left = line.slice(indent.length)
  if (left.startsWith('#')) return [{ text: indent }, { text: left, kind: 'comment' }]
  const out: Token[] = [{ text: indent }]
  // A list item: "- ", or one in another, "- - ".
  while (/^-(\s|$)/.test(left)) {
    const dash = /^-\s*/.exec(left)![0]
    out.push({ text: dash, kind: 'punct' })
    left = left.slice(dash.length)
  }
  const key = yamlKey.exec(left)
  if (key) {
    out.push({ text: key[1], kind: 'key' }, { text: key[2] }, { text: ':', kind: 'punct' })
    left = left.slice(key[0].length)
  }
  out.push(...yamlValue(left))
  return out
})

const langs: Record<Lang, (text: string) => Token[]> = { shell, json, yaml, env, headers, 'header-list': headerList, sql, mongo, xml, markdown, value, output, text: (text) => [{ text }] }
