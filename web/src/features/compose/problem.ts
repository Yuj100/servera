import { errorMessage, isApiError } from '@/lib/api'
import type { ComposePlan } from '@/lib/types'

/** What is wrong with a Compose file: the line it stands on, when that is known, and one sentence. */
export interface Problem {
  line?: number
  text: string
  /** Variables without which the file cannot be read. */
  needs?: string[]
}

/** Nobody answered, or only what stands in front of Servera did. */
export const isAway = (err: unknown) => isApiError(err) && [0, 502, 503, 504].includes(err.status)

/** The project the file goes into was deleted meanwhile. */
export const isGone = (err: unknown) => isApiError(err) && err.status === 404

/** Why something failed, when it may not be the file. */
export const whyNot = (err: unknown) => (isAway(err) ? 'Cannot reach Servera.' : isGone(err) ? 'This project no longer exists.' : errorMessage(err))

/**
 * The server's message about a file, in words for the person who has to mend it. The parser says
 * where it gave up ("line 5: did not find expected key"), not what to change; anything not known
 * here is said as it came.
 */
export function readProblem(message: string, content: string): Problem {
  const file = new Lines(content)
  const msg = message.replace(/^this is not a valid Compose file: /i, '').replace(/\s+/g, ' ').trim()
  for (const [pattern, say] of RULES) {
    const m = pattern.exec(msg)
    const problem = m && say(m, file, file.spot(msg))
    if (problem) return { ...problem, text: problem.text.replace('{n}', String(problem.line)) }
  }
  return { line: file.spot(msg).line, text: sentence(msg.replace(/^((construct errors|validating compose\.yaml|line \d+): )+/, '').replace(/: invalid compose project$/, '')) }
}

/** What of a sound file does not come along: services of a profile, and what it includes. */
export function leftOut(content: string, plan: ComposePlan): Problem[] {
  const file = new Lines(content)
  const names = (plan.skipped ?? []).map((s) => s.name)
  const out: Problem[] = []
  if (names.length === 1) out.push({ line: file.lineOf(`services.${names[0]}.profiles`), text: `“${names[0]}” is not imported: it has a profile.` })
  if (names.length > 1) {
    const which = names.length === 2 ? `“${names[0]}” and “${names[1]}”` : `${names.length} services`
    out.push({ line: file.lineOf(`services.${names[0]}.profiles`), text: `${which} are not imported: they have a profile.` })
  }
  const include = file.find((l) => /^include:/.test(l))
  if (include) out.push({ line: include, text: 'The files this one includes are not imported.' })
  return out
}

/** Where the parser stopped: that line, and the one above it that says something. */
interface Spot {
  line?: number
  at: string
  above: string
  aboveLine?: number
}

type Rule = [RegExp, (m: RegExpExecArray, file: Lines, spot: Spot) => Problem | undefined]

const TAKES: Record<string, string> = {
  mapping: 'settings below it, not a value',
  array: 'a list',
  string: 'a text',
  integer: 'a whole number',
  number: 'a number',
  boolean: 'true or false',
}
const SECTION: Record<string, string> = { volume: 'volumes', network: 'networks', secret: 'secrets', config: 'configs' }

const RULES: Rule[] = [
  [/\(it needs ([^)]+)\)$/, (m, f) => {
    const needs = m[1].split(', ')
    return { line: f.find((l) => needs.some((n) => l.includes(`\${${n}`) || l.includes(`$${n}`))), text: `Give ${list(needs)} a value first.`, needs }
  }],
  [/mapping key "(.+?)" already defined at line (\d+)/, (m, _f, s) => ({ line: s.line, text: `“${m[1]}” is here twice: it is already on line ${m[2]}.` })],
  [/unknown anchor '(.+?)' referenced/, (m, _f, s) => ({ line: s.line, text: `“${m[1]}” is not defined in this file.` })],
  [/expected ',' or '([\]}])'/, (m, _f, s) => {
    const opened = m[1] === ']' ? '[' : '{'
    return { line: s.above.includes(opened) && !s.above.includes(m[1]) ? s.aboveLine : s.line, text: `A “${m[1]}” is missing on line {n}.` }
  }],
  [/did not find expected node content/, (_m, _f, s) => {
    const opened = /[[{](?=[^\]}]*$)/.exec(s.at)?.[0]
    return opened ? { line: s.line, text: `A “${opened === '[' ? ']' : '}'}” is missing on line {n}.` } : undefined
  }],
  [/expected '-' indicator/, (_m, _f, s) => ({ line: s.line, text: 'Line {n} is in a list: it starts with “-”.' })],
  // A quote left open is noticed further down, as something else.
  [/did not find expected|cannot start any token|could not find expected|are not allowed in this context|end of stream/, (_m, _f, s) =>
    openQuote(s.above) ? { line: s.aboveLine, text: OPEN_QUOTE } : openQuote(s.at) ? { line: s.line, text: OPEN_QUOTE } : undefined],
  [/cannot start any token/, (_m, _f, s) => {
    if (/^ *\t/.test(s.at)) return { line: s.line, text: 'Line {n} is indented with a tab: use spaces.' }
    const first = /(?::|^\s*-)\s+([^\s\w"'])/.exec(s.at)?.[1]
    return { line: s.line, text: first ? `A value that starts with “${first}” goes in quotes.` : 'The value on line {n} goes in quotes.' }
  }],
  [/could not find expected ':'/, (_m, f, s) => ({ line: f.nameless(s.line), text: 'A “:” is missing on line {n}.' })],
  [/mapping values are not allowed/, (_m, _f, s) => {
    if (s.above && !/:(\s|$)/.test(s.above) && !/^\s*- /.test(s.above)) return { line: s.aboveLine, text: 'A “:” is missing on line {n}.' }
    if ((s.at.match(/:\s/g)?.length ?? 0) > 1) return { line: s.line, text: 'The value on line {n} has a “:” in it: put it in quotes.' }
    return { line: s.line, text: INDENT }
  }],
  [/did not find expected|are not allowed in this context/, (_m, _f, s) => ({ line: s.line, text: INDENT })],
  [/cannot (?:construct|unmarshal)/, (_m, _f, s) => (s.line === 1 ? { line: 1, text: 'This is not a Compose file.' } : undefined)],
  [/^it has no services$/, () => ({ text: 'This file has no services.' })],
  // Then what the file says, against what Compose knows.
  [/(services\.\S+) must be an? (\w+)/, (m, f) => ({ line: f.lineOf(m[1]), text: `“${last(m[1])}” takes ${TAKES[m[2]] ?? m[2]}.` })],
  [/(services\.\S+) false schema/, (m, f) => ({ line: f.lineOf(m[1]), text: `Compose does not know “${last(m[1])}”.` })],
  [/(services\S*) additional properties '(.+?)'/, (m, f) => ({
    line: f.lineOf(`${m[1]}.${m[2]}`),
    text: m[1] === 'services' ? `A service cannot be called “${m[2]}”.` : `Compose does not know “${m[2]}”.`,
  })],
  [/service "(.+?)" has neither an image/, (m, f) => ({ line: f.lineOf(`services.${m[1]}`), text: `“${m[1]}” needs an image or a build.` })],
  [/service "(.+?)" depends on undefined service "(.+?)"/, (m, f) => ({ line: f.lineOf(`services.${m[1]}.depends_on`), text: `“${m[2]}” is not a service of this file.` })],
  [/service "(.+?)" refers to undefined (\w+) (.+?):/, (m, f) => ({
    line: f.lineOf(`services.${m[1]}.${SECTION[m[2]] ?? m[2]}`),
    text: `“${m[3]}” is not among the file's ${SECTION[m[2]] ?? m[2]}.`,
  })],
  [/'services\[(.+?)\]\.(\S+)' invalid \w+: '(.*?)'/, (m, f) => ({ line: f.lineOf(`services.${m[1]}.${m[2]}`), text: `“${last(m[2])}” cannot be “${m[3]}”.` })],
  [/interpolating (services\.\S+): failed to cast.*parsing "(.*?)"/, (m, f) => ({ line: f.only(m[2]) ?? f.lineOf(m[1]), text: `“${last(m[1])}” cannot be “${m[2]}”.` })],
  [/invalid interpolation format for (services\.\S+?)\.? /, (m, f) => ({ line: f.lineOf(m[1]), text: 'A “$” that starts no variable is written “$$”.' })],
  [/invalid (?:host|container)Port: (.+)$/, (m, f) => ({ line: f.only(m[1]), text: `“${m[1]}” is not a port.` })],
  [/open \/?(.+?): no such file/, (m, f) => ({ line: f.only(m[1]), text: `${m[1]} is not part of this import: put what it holds in this file.` })],
  [/^circular reference/i, () => ({ text: 'These services extend each other in a circle.' })],
]

const INDENT = 'Line {n} is not indented like the ones above it.'
const OPEN_QUOTE = 'A quote is opened on line {n} and not closed.'

const steps = (path: string) => path.split('.').filter((p) => !p.startsWith('['))
const last = (path: string) => steps(path).at(-1)
const list = (names: string[]) => (names.length < 2 ? names[0] : `${names.slice(0, -1).join(', ')} and ${names.at(-1)}`)
const sentence = (s: string) => (s ? s[0].toUpperCase() + s.slice(1) + (/[.!?]$/.test(s) ? '' : '.') : s)
/** A line that says nothing: empty, or a comment. */
const blank = (l: string) => /^\s*(#|$)/.test(l)
const indent = (l: string) => l.search(/\S|$/)
/** An odd number of quotes of one kind, an apostrophe in a word aside. */
const openQuote = (l: string) => [/"/g, /(?<!\w)'|'(?!\w)/g].some((q) => (l.replace(/\\"/g, '').match(q)?.length ?? 0) % 2 === 1)

class Lines {
  private lines: string[]
  constructor(content: string) {
    this.lines = content.split('\n')
  }

  /** The parser stops after the last line when something was left open: the last that says something is meant. */
  spot(msg: string): Spot {
    const said = Number(/\bline (\d+)\b/.exec(msg)?.[1] ?? 0)
    if (!said) return { at: '', above: '' }
    const line = this.upTo(said) || 1
    const above = this.upTo(line - 1)
    return { line, at: this.lines[line - 1], above: above ? this.lines[above - 1] : '', aboveLine: above || undefined }
  }

  private upTo(n: number): number {
    let line = Math.min(n, this.lines.length)
    while (line > 0 && blank(this.lines[line - 1])) line--
    return line
  }

  /** The setting without its colon: this line, or the one whose list or text runs down to it. */
  nameless(line = 0): number | undefined {
    for (let i = line; i > 0; i--) {
      const l = this.lines[i - 1]
      if (blank(l) || /^\s*- /.test(l)) continue
      if (!/:(\s|$)/.test(l)) return i
      if (i < line) break
    }
    return line || undefined
  }

  find(test: (l: string) => boolean): number | undefined {
    const i = this.lines.findIndex((l) => !blank(l) && test(l))
    return i < 0 ? undefined : i + 1
  }

  /** The one line that holds a word of the message. */
  only(word: string): number | undefined {
    const hits = word ? this.lines.flatMap((l, i) => (l.includes(word) ? [i + 1] : [])) : []
    return hits.length === 1 ? hits[0] : undefined
  }

  /** The line of a setting, by its path ("services.web.ports"), or of the last part of it that is there. */
  lineOf(path: string): number | undefined {
    let from = 0
    let parent = -1
    let line: number | undefined
    for (const key of steps(path)) {
      let at = -1
      for (let i = from; i < this.lines.length; i++) {
        const l = this.lines[i]
        if (blank(l)) continue
        if (indent(l) <= parent) break // the block has ended
        if (new RegExp(`^\\s*(?:- )?["']?${key.replace(/[^\w]/g, '\\$&')}["']?\\s*:(\\s|$)`).test(l)) {
          at = i
          break
        }
      }
      if (at < 0) return line
      line = at + 1
      parent = indent(this.lines[at])
      from = at + 1
    }
    return line
  }
}
