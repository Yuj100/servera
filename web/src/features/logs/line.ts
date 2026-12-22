import { absoluteTime } from '@/lib/format'
import { stripAnsi } from '@/lib/logStreams'
import { replicaIndex } from '@/lib/replicas'
import type { LogRecord } from '@/lib/types'

/** A line as every log of the app shows it: when, a few short words, what it says. */
export interface Line {
  key: string
  ts: string
  text: string
  /** The fields of a structured line, after its message. */
  fields?: Array<[name: string, value: string]>
  /** What stands between the time and the message, by the column it belongs to. */
  cells?: Record<string, string>
  /** Where it was written. Lines of one place can belong together; one without a place stands alone. */
  place?: string
  error?: boolean
  /** Said by Servera, not by the program. */
  aside?: boolean
}

/** A short word that stands at the same place in every line. */
export interface Column {
  id: string
  width: string
  /** Its words end at the same place, as numbers do. */
  end?: boolean
}

/** A moment to the thousandth of a second, as its line says it once open. */
export function exactTime(ts: string): string {
  const part = /\.(\d{3})/.exec(ts)
  return absoluteTime(ts) + (part ? `.${part[1]}` : '')
}

const QUARTER = 15 * 60_000

/**
 * Whether a time a program wrote is the one the line has already: to the second or two it takes to
 * arrive, in any time zone, since most programs do not say which one they mean.
 */
export function sameMoment(written: number, ts: string): boolean {
  const apart = Math.abs(written - Date.parse(ts))
  if (!(apart <= 14 * 3_600_000 + 2000)) return false
  const off = apart % QUARTER
  return off <= 2000 || QUARTER - off <= 2000
}

const STAMP = /^\[?(\d{4})[-/](\d\d)[-/](\d\d)[T ](\d\d):(\d\d):(\d\d)(?:[.,](\d{1,3})\d*)?\s*(?:Z|UTC|GMT|[+-]\d\d:?\d\d)?\]?\s+/

/** The message without the time it begins with, when that says what the line's own time says. */
export function withoutStamp(text: string, ts: string): string {
  const m = STAMP.exec(text)
  if (!m) return text
  const [, y, mo, d, h, mi, s, ms = '0'] = m
  if (!sameMoment(Date.UTC(+y, +mo - 1, +d, +h, +mi, +s, +ms.padEnd(3, '0')), ts)) return text
  return text.slice(m[0].length) || text
}

/** Fields every line of a logger has and nobody reads: its process, its container, its format. */
const ROUTINE = new Set(['pid', 'hostname', 'v'])
const CLOCK = /^@?(time|timestamp|ts|datetime)$/i

function toldByTime(name: string, value: unknown, ts: string): boolean {
  if (!CLOCK.test(name)) return false
  if (typeof value === 'number') return sameMoment(value < 1e11 ? value * 1000 : value, ts)
  return typeof value === 'string' && sameMoment(Date.parse(value), ts)
}

/** A field's value in full. */
function valueText(v: unknown): string {
  return typeof v === 'string' ? v : JSON.stringify(v)
}

/** A field's value beside a message: one short line; of a failure, what it says of itself. */
function brief(v: unknown): string {
  let text = valueText(v)
  if (v && typeof v === 'object' && !Array.isArray(v)) {
    const e = v as { type?: unknown; name?: unknown; message?: unknown }
    if (typeof e.message === 'string') {
      const kind = [e.type, e.name].find((x) => typeof x === 'string' && x)
      text = kind ? `${kind as string}: ${e.message}` : e.message
    }
  }
  text = text.slice(0, 400).replace(/\s+/g, ' ').trim()
  return text.length > 160 ? `${text.slice(0, 159).trimEnd()}…` : text
}

/** One thing a line says, by name. */
export interface Fact {
  name: string
  value: string
  /** The search can ask for it: a field of the line itself, not one inside another. */
  asked: boolean
}

/** The fields of a structured line, the ones inside others by their whole name ("err.message"), the ones nobody reads last. */
export function factsOf(r: LogRecord): Fact[] {
  const out: Fact[] = []
  const add = (name: string, v: unknown, inside: boolean) => {
    if (v && typeof v === 'object' && !Array.isArray(v) && Object.keys(v).length) {
      for (const [k, x] of Object.entries(v)) add(`${name}.${k}`, x, true)
    } else out.push({ name, value: valueText(v), asked: !inside && v !== null && v !== '' && typeof v !== 'object' })
  }
  const all = Object.entries(r.attributes ?? {})
  const rarely = ([name, v]: [string, unknown]) => ROUTINE.has(name) || toldByTime(name, v, r.ts)
  for (const [name, v] of [...all.filter((f) => !rarely(f)), ...all.filter(rarely)]) add(name, v, false)
  return out
}

const known = new WeakMap<LogRecord, Line>()

/** A stored line as it is read: without colour codes, and without what it only repeats. */
export function lineOf(r: LogRecord): Line {
  const before = known.get(r)
  if (before) return before
  const fields = Object.entries(r.attributes ?? {})
    .filter(([name, v]) => !ROUTINE.has(name) && !toldByTime(name, v, r.ts))
    .map(([name, v]): [string, string] => [name, brief(v)])
  // One space before a line is a habit of some programs, not a place in what came before it.
  let text = withoutStamp(stripAnsi(r.message).replace(/^(?:\n+| (?=\S))/, '').trimEnd(), r.ts)
  // A JSON line without a message is its fields, which follow anyway.
  if (fields.length && text.startsWith('{') && text.endsWith('}')) text = ''
  const line: Line = {
    key: String(r.id),
    ts: r.ts,
    text,
    ...(fields.length ? { fields } : {}),
    cells: { service: r.service, replica: replicaName(r.replica) },
    place: r.replica || r.serviceId,
    error: r.level === 'error',
  }
  known.set(r, line)
  return line
}

/** A replica as people count them: the first is #1. */
export function replicaName(container: string): string {
  const i = replicaIndex(container)
  return i < 0 ? container : `#${i + 1}`
}

/** How a line stands to the one before it: these flags, and above them how many lines ago its second was said. */
export type Mark = number
/** A line, and its mark. */
type Last = readonly [Line, Mark]
/** It goes on from the line right before it: a stack trace, a printed object. */
export const GOES_ON = 1
/** It is an error, or part of one. */
export const FAILS = 2
/** It was written in the same second, which a line a little above it says. */
export const SAME_TIME = 4
/** It was written by the same service. */
export const SAME_SERVICE = 8
/** It was written at the same place, which is one replica of a service. */
export const SAME_PLACE = 16
const AGO = 5
/** A second that goes on for longer is said again every so many lines, so that the time is always in sight. */
const AGAIN = 8

/** How a line begins that goes on from any before it: blank, set in, closing what was opened, or a step of a stack trace. */
const GOES = /^(\s*$|\s{2}|\t|[}\])]+[;,]?$|at |Caused by\b|\.{3} \d+ more|goroutine \d+ \[|created by |Stack trace:$|#\d+ (\S+\(\d+\)|\{main\})|During handling of the above |The above exception )/
/** And one that does so only after a certain other: a call in Go after the place of the one before it, what Python raised after where. */
const AFTER: Array<[line: RegExp, before: RegExp]> = [
  [/^[\w./-]+\.\S+\(.*\)$/, /^(goroutine \d+ \[|\t)/],
  [/^([a-z_]\w*(\.\w+)+|\w*(Error|Exception|Exit|Interrupt|Timeout|Warning))(: |:?$)/, /^ {2,}(?! |at )/],
]

/** Whether a line goes on from the one its place wrote before it: a program wrote both in one breath. */
function goesOn(l: Line, prev: Line | undefined): boolean {
  if (l.place === undefined || l.place !== prev?.place || Math.abs(Date.parse(l.ts) - Date.parse(prev.ts)) >= 1000) return false
  return GOES.test(l.text) || AFTER.some(([line, before]) => line.test(l.text) && before.test(prev.text))
}

const second = (l: Line) => Math.floor(Date.parse(l.ts) / 1000)

/**
 * What a program writes in one breath over several lines arrives as lines of their own: the ones that
 * go on from the first share its red, also where another program wrote in between. `last` is the last
 * line of the same place, where that is not the one right before.
 */
export function markOf(l: Line, prev: Line | undefined, prevMark: Mark, last?: Last): Mark {
  const [own, ownMark] = last ?? [prev, prevMark]
  const part = goesOn(l, own)
  const on = part && own === prev
  const fails = l.error || (part && !!(ownMark & FAILS))
  let ago = prev && second(l) === second(prev) ? (prevMark >> AGO) + 1 : 0
  if (ago >= AGAIN && !on) ago = 0
  const placed = l.place !== undefined && prev?.place !== undefined
  return (
    (on ? GOES_ON : 0) |
    (fails ? FAILS : 0) |
    (ago ? SAME_TIME : 0) |
    (placed && l.cells?.service === prev.cells?.service ? SAME_SERVICE : 0) |
    (placed && l.place === prev.place ? SAME_PLACE : 0) |
    (ago << AGO)
  )
}

/** The nearest line of the same place, a step at a time back or on, and no further than what is said in one breath. */
function neighbour(lines: Line[], at: number, step: 1 | -1): number {
  const { place, ts } = lines[at]
  for (let i = at + step; place !== undefined && lines[i] && Math.abs(Date.parse(lines[i].ts) - Date.parse(ts)) < 1000; i += step) if (lines[i].place === place) return i
  return -1
}

/** Whether a message begins with the line at a place, rather than goes on with it. */
export const beginsAt = (lines: Line[], at: number) => !goesOn(lines[at], lines[neighbour(lines, at, -1)])

/** Every line of the message that the line at a place is part of, in order: others may have written in between. */
export function messageAt(lines: Line[], at: number): number[] {
  const all = [at]
  while (!beginsAt(lines, all[0])) all.unshift(neighbour(lines, all[0], -1))
  for (let next = at; (next = neighbour(lines, next, 1)) >= 0 && !beginsAt(lines, next); ) all.push(next)
  return all
}

/** The records of the message that a line is part of. */
export function messageOf(records: LogRecord[], id: number): LogRecord[] {
  const at = records.findIndex((r) => r.id === id)
  if (at < 0) return []
  return messageAt(records.map(lineOf), at).map((i) => records[i])
}

/** The lines that messages begin with: one stands for all of its message. */
export function firstLines(lines: Line[]): Line[] {
  return lines.filter((_, i) => beginsAt(lines, i))
}

/** Lines that are drawn together. One that has not changed is the same object as before. */
export interface Chunk {
  key: string
  /** The day all of its lines are of. */
  day: string
  lines: Line[]
  marks: Mark[]
}

export const FULL = 64

const dayOf = (ts: string) => new Date(ts).toDateString()

/** The last line of every place so far. */
type Lasts = Map<string | undefined, Last>

function build(lines: Line[], prev: Line | undefined, prevMark: Mark, lasts: Lasts): Chunk[] {
  const out: Chunk[] = []
  let c: Chunk | undefined
  for (const l of lines) {
    const mark = markOf(l, prev, prevMark, lasts.get(l.place))
    lasts.set(l.place, [l, mark])
    const day = dayOf(l.ts)
    if (!c || c.day !== day || c.lines.length === FULL) {
      c = { key: l.key, day, lines: [], marks: [] }
      out.push(c)
    }
    c.lines.push(l)
    c.marks.push(mark)
    prev = l
    prevMark = mark
  }
  return out
}

/**
 * The lines in chunks, keeping every chunk of `before` that is still whole: thousands of lines stay
 * drawn while a few arrive at the end, older ones at the start, or the oldest are let go.
 */
export function chunked(lines: Line[], before: Chunk[]): Chunk[] {
  const starts = new Map(before.map((c) => [c.lines[0].key, c]))
  const out: Chunk[] = []
  let run: Line[] = []
  const last = () => {
    const c = out.at(-1)
    return [c?.lines.at(-1), c?.marks.at(-1) ?? 0] as const
  }
  const lasts: Lasts = new Map()
  const flush = () => {
    if (run.length) out.push(...build(run, ...last(), lasts))
    run = []
  }
  for (let i = 0; i < lines.length; ) {
    const c = starts.get(lines[i].key)
    const end = i + (c?.lines.length ?? 0)
    // The last chunk goes on filling up rather than being followed by many small ones.
    const kept = c && end <= lines.length && (c.lines.length === FULL || end === lines.length || dayOf(lines[end].ts) !== c.day) && c.lines.every((l, k) => l.key === lines[i + k].key)
    if (!kept) {
      run.push(lines[i++])
      continue
    }
    flush()
    if (stands(c, ...last(), lasts)) {
      out.push(c)
      c.lines.forEach((l, k) => lasts.set(l.place, [l, c.marks[k]]))
    } else out.push(...build(c.lines, ...last(), lasts))
    i = end
  }
  flush()
  return out
}

/** Whether the marks of a chunk are still right after what stands before it now: only the first line of each place can tell. */
function stands(c: Chunk, prev: Line | undefined, prevMark: Mark, lasts: Lasts): boolean {
  const seen = new Set<string | undefined>()
  return c.lines.every((l, k) => {
    if (seen.has(l.place)) return true
    seen.add(l.place)
    return markOf(l, k ? c.lines[k - 1] : prev, k ? c.marks[k - 1] : prevMark, lasts.get(l.place)) === c.marks[k]
  })
}

/** A text split at the words that are looked for, so they can be marked: every second piece is one. */
export function pieces(text: string, words: string[]): string[] {
  if (!words.length || !text) return [text]
  const any = words.map((w) => w.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')).join('|')
  return text.split(new RegExp(`(${any})`, 'gi'))
}
