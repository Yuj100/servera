import type { Problem } from './problem'

/*
 * A MongoDB document as a person writes it, in the shell's notation or as Extended JSON, read into
 * the Extended JSON the server takes. Numbers keep the digits they were typed with.
 */

export type Read = { json: string } | { problem: Problem }

class Stop extends Error {
  readonly problem: Problem
  constructor(text: string, from: number, to: number) {
    super(text)
    this.problem = { text, at: { from, to } }
  }
}

const text = (v: string) => JSON.stringify(v)

const SPACE = /(?:\s+|\/\/[^\n]*|\/\*[^]*?\*\/)*/y
const NAME = /[\p{L}_$][\p{L}\p{N}_$]*/uy
const ESCAPE = /\\(?:u([0-9a-f]{4})|x([0-9a-f]{2}))/iy
const NUMBER = /[+-]?(?:\d+\.?\d*|\.\d+)(?:e[+-]?\d+)?/iy
const WORD = /(?:new\s+)?([A-Za-z_$][\w$]*)/y
const LETTERS = /[\w$]+|[^]/y

/** What the shell's constructors stand for in Extended JSON; arguments come as JSON. */
const CONSTRUCTORS: Record<string, (args: string[]) => string | undefined> = {
  ObjectId: ([v]) => (/^"[0-9a-f]{24}"$/i.test(v ?? '') ? `{"$oid":${v}}` : undefined),
  ISODate: ([v]) => dateOf(v),
  Date: ([v]) => dateOf(v),
  NumberLong: ([v]) => (/^"?-?\d+"?$/.test(v ?? '') ? `{"$numberLong":${quoted(v)}}` : undefined),
  NumberDecimal: ([v]) => (v ? `{"$numberDecimal":${quoted(v)}}` : undefined),
  NumberInt: ([v]) => (/^"?-?\d+"?$/.test(v ?? '') ? unquoted(v) : undefined),
  UUID: ([v]) => (/^"[0-9a-f-]{32,36}"$/i.test(v ?? '') ? `{"$uuid":${v}}` : undefined),
  BinData: ([kind, v]) => (/^\d+$/.test(kind ?? '') && v?.startsWith('"') ? `{"$binary":{"base64":${v},"subType":${text(Number(kind).toString(16).padStart(2, '0'))}}}` : undefined),
  RegExp: ([pattern, options = '""']) => (pattern?.startsWith('"') ? `{"$regularExpression":{"pattern":${pattern},"options":${options}}}` : undefined),
  Timestamp: ([v]) => (v?.startsWith('{') ? `{"$timestamp":${v}}` : undefined),
  MinKey: () => '{"$minKey":1}',
  MaxKey: () => '{"$maxKey":1}',
}
CONSTRUCTORS.Long = CONSTRUCTORS.NumberLong
CONSTRUCTORS.Decimal128 = CONSTRUCTORS.NumberDecimal
CONSTRUCTORS.Int32 = CONSTRUCTORS.NumberInt

const quoted = (v: string) => (v.startsWith('"') ? v : text(v))
const unquoted = (v: string) => v.replaceAll('"', '')

function dateOf(v: string | undefined): string | undefined {
  if (v === undefined) return `{"$date":${text(new Date().toISOString())}}`
  if (/^-?\d+$/.test(v)) return `{"$date":{"$numberLong":${text(v)}}}`
  if (/^\{"\$numberLong"/.test(v)) return `{"$date":${v}}`
  const at = v.startsWith('"') ? Date.parse(JSON.parse(v) as string) : NaN
  return Number.isNaN(at) ? undefined : `{"$date":${text(new Date(at).toISOString())}}`
}

/** Reads one document. What is wrong with it is said at its place. */
export function readDocument(source: string): Read {
  let i = 0
  const stop = (words: string, from = i, to = from + 1): never => {
    // At the end there is nothing to underline but the last letter.
    const end = source.trimEnd().length
    throw new Stop(words, Math.min(from, Math.max(0, end - 1)), Math.min(Math.max(to, from + 1), Math.max(1, end)))
  }
  const at = (what: RegExp) => {
    what.lastIndex = i
    return what.exec(source)
  }
  const space = () => {
    i += at(SPACE)![0].length
  }
  const string = (): string => {
    const from = i
    const quote = source[i++]
    let out = ''
    while (source[i] !== quote) {
      const c = source[i]
      if (c === undefined || c === '\n') stop('The quote is not closed', from, i)
      if (c !== '\\') {
        out += c
        i++
        continue
      }
      const e = source[i + 1]
      const code = at(ESCAPE)
      if (code) {
        out += String.fromCharCode(parseInt(code[1] ?? code[2], 16))
        i += code[0].length
      } else {
        out += { n: '\n', t: '\t', r: '\r', b: '\b', f: '\f', v: '\v', '0': '\0', '\n': '' }[e] ?? e
        i += 2
      }
    }
    i++
    return out
  }
  /** What stands between two brackets, separated by commas; one too many at the end is fine. */
  const list = (end: string, item: () => string): string[] => {
    const from = i++
    const out: string[] = []
    for (;;) {
      space()
      if (source[i] === end) {
        i++
        return out
      }
      if (source[i] === undefined) stop(`${source[from]} is not closed`, from)
      out.push(item())
      space()
      if (source[i] === ',') i++
      else if (source[i] !== end) {
        if (source[i] === undefined) stop(`${source[from]} is not closed`, from)
        stop('A comma is missing before this', i, i + at(LETTERS)![0].length)
      }
    }
  }
  const pair = (): string => {
    const from = i
    const name = source[i] === '"' || source[i] === "'" ? string() : at(NAME)?.[0]
    if (name === undefined) return stop('A name is missing here')
    if (i === from) i += name.length
    space()
    if (source[i] !== ':') stop('A colon is missing after this name', from, i)
    i++
    return `${text(name)}:${value()}`
  }
  const value = (): string => {
    space()
    const from = i
    const c = source[i]
    if (c === '{') return `{${list('}', pair).join(',')}}`
    if (c === '[') return `[${list(']', value).join(',')}]`
    if (c === '"' || c === "'") return text(string())
    const number = at(NUMBER)?.[0]
    if (number) {
      i += number.length
      const plain = number.replace(/^\+/, '').replace(/^(-?)\./, '$10.').replace(/\.(?=e|$)/i, '').replace(/^(-?)0+(?=\d)/, '$1')
      // More digits than a double holds are a 64-bit number.
      return /^-?\d+$/.test(plain) && !Number.isSafeInteger(Number(plain)) ? `{"$numberLong":${text(plain)}}` : plain
    }
    const word = at(WORD)
    if (!word) return stop('A value is missing here')
    i += word[0].length
    if (['true', 'false', 'null'].includes(word[0])) return word[0]
    space()
    const make = Object.hasOwn(CONSTRUCTORS, word[1]) ? CONSTRUCTORS[word[1]] : undefined
    if (source[i] !== '(') return stop(make ? `${word[1]} takes its value in brackets` : `A text stands in quotes: "${word[0]}"`, from, from + word[0].length)
    const args = list(')', value)
    const made = make?.(args)
    if (made === undefined) stop(make ? `${word[1]} does not take this` : `There is no ${word[1]} here`, from, i)
    return made!
  }
  try {
    space()
    if (source[i] !== '{') stop('A document begins with {')
    const json = value()
    space()
    if (i < source.length) stop('There is more after the end of the document', i, source.length)
    return { json }
  } catch (e) {
    if (e instanceof Stop) return { problem: e.problem }
    throw e
  }
}
