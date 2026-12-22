// What a column holds, from the type as PostgreSQL or MySQL writes it, and how wide it stands.

export type Kind = 'number' | 'boolean' | 'time' | 'json' | 'binary' | 'choice' | 'text' | 'other'

const NUMBER = /^(smallint|integer|bigint|numeric|real|double|decimal|money|int|tinyint|mediumint|float|oid)\b/
const TIME = /^(timestamp|date|time|datetime|year)\b/
const TEXT = /^(text|character|varchar|char|bpchar|name|citext|tinytext|mediumtext|longtext)\b/
const BINARY = /^(bytea|blob|tinyblob|mediumblob|longblob|binary|varbinary)\b/

export function kindOf(type: string | undefined): Kind {
  if (!type || type.endsWith('[]')) return 'other'
  if (NUMBER.test(type)) return 'number'
  if (/^bool/.test(type)) return 'boolean'
  if (TIME.test(type)) return 'time'
  if (/^jsonb?\b/.test(type)) return 'json'
  if (BINARY.test(type)) return 'binary'
  if (/^enum\(/.test(type)) return 'choice'
  if (TEXT.test(type)) return 'text'
  return 'other'
}

/** The type in as many letters as it needs: "timestamp with time zone" is timestamptz. */
export function shortType(type: string): string {
  return type
    .replace(/^character varying/, 'varchar')
    .replace(/^character(?=\(|$|\[)/, 'char')
    .replace(/^timestamp(\(\d\))? with time zone/, 'timestamptz')
    .replace(/^timestamp(\(\d\))? without time zone/, 'timestamp')
    .replace(/^time(\(\d\))? with time zone/, 'timetz')
    .replace(/^time(\(\d\))? without time zone/, 'time')
    .replace(/^double precision/, 'double')
    .replace(/^bit varying/, 'varbit')
    .replace(/^(enum|set)\(.*\)$/, '$1')
    .replace(/^(?:"[^"]*"|\w+)\.(?=["\w])/, '')
    .replace(/^"(.*)"(\[\])?$/, '$1$2')
}

/** The values MySQL writes into a column's own type: enum('open','paid'). */
export function typeChoices(type: string): string[] | undefined {
  if (!/^enum\(/.test(type)) return undefined
  return [...type.matchAll(/'((?:[^']|'')*)'/g)].map((m) => m[1].replaceAll("''", "'"))
}

/** Results of a query come without types: what a column holds, by what is in it. */
export function kindOfValues(values: Array<string | null>): Kind {
  const some = values.filter((v) => v !== null)
  if (some.length === 0) return 'other'
  // A leading zero makes a code of it, not an amount.
  if (some.every((v) => /^-?(\d+|\d*\.\d+)(e[+-]?\d+)?$/i.test(v) && !/^-?0\d/.test(v))) return 'number'
  return some.every((v) => /^(\\x|0x)([0-9a-f]{2})*$/i.test(v)) ? 'binary' : 'other'
}

const MONO = 7.85 // a character of a value (13 px mono)
const NAME = 7.4 // of a name (13 px)
const TYPE = 6.6 // of a type (12 px)
const PAD = 24
const ARROW = 22 // the order's arrow, beside the name
const NARROWEST = 72
/** Where a column stops by itself; a longer value is cut there, and read whole in its row. */
const WIDEST = 320

/** The width that shows the name, the type and the longest value whole. */
export function naturalWidth(name: string, type: string | undefined, values: Array<string | null | undefined>): number {
  const head = name.length * NAME + (type ? shortType(type).length * TYPE + 6 : 0) + ARROW
  let longest = 0
  for (const v of values) longest = Math.max(longest, v == null ? 4 : v.length)
  return Math.max(NARROWEST, Math.ceil(Math.max(head, longest * MONO) + PAD))
}

/**
 * The widths a table opens with: every column as wide as it needs up to a limit, and what is left of
 * the window goes to the columns that were cut, so nothing is shortened beside empty space.
 */
export function fitWidths(natural: number[], room: number): number[] {
  const widths = natural.map((w) => Math.min(w, WIDEST))
  let left = room - widths.reduce((a, b) => a + b, 0)
  let cut = [...natural.keys()].filter((i) => natural[i] > widths[i])
  while (left >= cut.length && cut.length > 0) {
    const share = Math.floor(left / cut.length)
    for (const i of cut) {
      const more = Math.min(share, natural[i] - widths[i])
      widths[i] += more
      left -= more
    }
    cut = cut.filter((i) => natural[i] > widths[i])
  }
  return widths
}
