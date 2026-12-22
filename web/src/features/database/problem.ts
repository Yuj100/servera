// What a database says when it refuses, split into the words to read first, the rest, and the place
// in the text a person wrote.

import { errorMessage } from '@/lib/api'
import { sentence } from './format'

export interface Problem {
  /** The first thing to read: `Column "nme" does not exist`. */
  text: string
  /** What else it says: the row it met, and what it suggests. */
  more?: string
  /** Where in the text, from and to. */
  at?: { from: number; to: number }
  /** It only reads, and this would change something. */
  writes?: boolean
}

const STATEMENTS = new Set(
  'abort alter analyze begin binlog call checkpoint close cluster comment commit copy create deallocate declare delete desc describe discard do drop end execute explain fetch flush grant handler help import insert install kill listen load lock merge move notify optimize prepare purge reassign refresh reindex release rename repair replace reset restore revoke rollback savepoint security select set show shutdown start stop table truncate uninstall unlisten unlock update use vacuum values with xa'.split(
    ' ',
  ),
)

/** What went wrong, where there is room for one sentence. */
export const refusal = (e: unknown) => readProblem(errorMessage(e)).text

/** Reads a refusal. `source` is the text that was run, to find the place in it. */
export function readProblem(message: string, source = ''): Problem {
  const refused = /^(.*?)(?::| ) ?turn on Allow Writes/ms.exec(message)
  if (refused) {
    const word = /^(\S+) cannot run read-only$/.exec(refused[1])?.[1]
    // A word no database knows is a slip of the hand, not a change.
    if (word && !STATEMENTS.has(word.toLowerCase())) return { text: `There is no statement ${word}`, at: placeOf(word, source) }
    return { text: sentence(refused[1].split('\n').at(-1)!), writes: true }
  }
  const text: string[] = []
  const more: string[] = []
  let line: string | undefined
  for (const part of message.split('\n')) {
    const said = /^(LINE \d+|DETAIL|HINT|CONTEXT|WHERE): *(.*)$/.exec(part)
    if (!said) (more.length > 0 ? more : text).push(part)
    else if (said[1].startsWith('LINE')) line ??= said[2]
    else if (said[1] === 'DETAIL' || said[1] === 'HINT') more.push(said[2])
  }
  const words = text.join('\n').replace(/^You have an error in your SQL syntax; check the manual that corresponds to your \w+ server version for the right syntax to use/, 'Syntax error')
  const at = place(words, line, source)
  return {
    // Where it stands is shown, not told.
    text: sentence(at ? words.replace(/^This is not a mongosh expression: (.*?) \(\d+:\d+\)$/, '$1') : words.replace(/ \(\d+:\d+\)$/, '')),
    more: more.length > 0 ? more.join('\n') : undefined,
    at,
  }
}

function place(message: string, line: string | undefined, source: string): Problem['at'] {
  if (!source) return undefined
  // mongosh counts from the line before the text.
  const at = /\((\d+):(\d+)\)$/.exec(message)
  if (at) {
    const from = source.split('\n', Number(at[1]) - 2).reduce((n, l) => n + l.length + 1, 0) + Number(at[2])
    return from < source.length ? { from, to: from + 1 } : undefined
  }
  const name = /"([^"]+)"/.exec(message)?.[1] ?? /'([^']+)'/s.exec(message)?.[1]
  if (line !== undefined) {
    // PostgreSQL writes the line it stopped at, and shortens a long one with dots.
    const wanted = line.replace(/^\.\.\.|\.\.\.$/g, '').replace(/;$/, '').trim()
    const start = wanted ? source.indexOf(wanted) : -1
    if (start >= 0) {
      const inside = name ? placeOf(name, wanted) : undefined
      return inside ? { from: start + inside.from, to: start + inside.to } : { from: start, to: start + wanted.length }
    }
  }
  if (!name) return undefined
  // MySQL says near what it stopped, or the name it does not know: 'shop.orders'.
  const near = / near '/.test(message) ? name.split('\n')[0] : name.split('.').at(-1)!
  return placeOf(near, source) ?? undefined
}

/** Where a word stands by itself, or else where these letters do. */
function placeOf(word: string, source: string): Problem['at'] {
  const escaped = word.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')
  const whole = new RegExp(`(?<![\\w$])${escaped}(?![\\w$])`, 'i').exec(source)
  const from = whole?.index ?? source.toLowerCase().indexOf(word.toLowerCase())
  return from >= 0 ? { from, to: from + word.length } : undefined
}
