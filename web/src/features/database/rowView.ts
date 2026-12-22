import type { DBColumn, DBRowsPage } from '@/lib/types'
import type { NewRow, RowEdit, Values } from './edits'
import { prettyJSON } from './format'
import type { GridRow } from './grid'

/** Rows read at once while scrolling. */
export const PAGE = 100

/**
 * How many rows the scrollbar stands for. A count that took too long comes back as the planner's
 * estimate for the whole table: near enough to scroll by, unless a filter leaves a part of it. Then
 * the end moves on while rows keep coming, until a page comes back short.
 */
export function rowsToShow({
  total,
  exact,
  filtered,
  end,
  reached,
}: {
  total: number
  exact: boolean
  filtered: boolean
  /** Where the rows ended, once that was seen. */
  end?: number
  /** Up to here the rows were there. */
  reached: number
}): { rows: number; sure: boolean } {
  if (exact) return { rows: total, sure: true }
  if (end !== undefined) return { rows: end, sure: true }
  return { rows: filtered || total < 0 ? reached + PAGE : Math.max(total, reached + PAGE), sure: false }
}

/** PostgreSQL writes a boolean as t and f; true and false is what it reads, too. */
export function plain(page: DBRowsPage): DBRowsPage {
  const at = page.columns.flatMap((c, i) => (/^bool/.test(c.type) ? [i] : []))
  if (at.length === 0) return page
  const word = (v: string | null) => (v === 't' ? 'true' : v === 'f' ? 'false' : v)
  return { ...page, rows: page.rows.map((r) => r.map((v, i) => (at.includes(i) ? word(v) : v))) }
}

/** The row's primary key; undefined when the table has none, or the row came without a part of it. */
export function keyOf(columns: DBColumn[], cells: ReadonlyArray<string | null>): Record<string, string> | undefined {
  const key: Record<string, string> = {}
  for (const [i, c] of columns.entries()) {
    if (!c.pk) continue
    const v = cells[i]
    if (v === null) return undefined
    key[c.name] = v
  }
  return Object.keys(key).length > 0 ? key : undefined
}

const cuts = new WeakMap<Pick<DBRowsPage, 'cut'>, Map<number, Set<number>>>()

/** The shortened cells of one row of a page. */
export function cutOf(page: Pick<DBRowsPage, 'cut'>, row: number): ReadonlySet<number> | undefined {
  let by = cuts.get(page)
  if (!by) {
    by = new Map()
    for (const [r, c] of page.cut) by.set(r, (by.get(r) ?? new Set()).add(c))
    cuts.set(page, by)
  }
  return by.get(row)
}

/** The same row read whole; undefined when another one stands in its place by now. */
export function wholeOf(cells: ReadonlyArray<string | null>, page: Pick<DBRowsPage, 'rows'>): ReadonlyArray<string | null> | undefined {
  const [read] = page.rows
  return read && cells.every((v, i) => (v === null || read[i] === null ? v === read[i] : read[i].startsWith(v))) ? read : undefined
}

const views = new WeakMap<object, { edit: RowEdit | undefined; row: GridRow }>()

/** A row as the grid shows it, with its held changes: the same object while nothing in it changes. */
export function rowView(id: string, columns: DBColumn[], cells: ReadonlyArray<string | null>, cut: ReadonlySet<number> | undefined, edit: RowEdit | undefined): GridRow {
  const known = views.get(cells)
  if (known && known.edit === edit) return known.row
  const changed = new Set<number>()
  const shown = edit ? [...cells] : cells
  if (edit) {
    for (const [i, c] of columns.entries()) {
      if (!(c.name in edit.values)) continue
      changed.add(i)
      ;(shown as Array<string | null>)[i] = edit.values[c.name]
    }
  }
  const row: GridRow = {
    id,
    cells: shown,
    cut: cut && changed.size > 0 ? new Set([...cut].filter((i) => !changed.has(i))) : cut,
    changed: changed.size > 0 ? changed : undefined,
    state: edit?.removed ? 'removed' : undefined,
  }
  views.set(cells, { edit, row })
  return row
}

const news = new WeakMap<NewRow, GridRow>()

export function newRowView(columns: DBColumn[], row: NewRow): GridRow {
  const known = news.get(row)
  if (known) return known
  const view: GridRow = {
    id: `new-${row.id}`,
    cells: columns.map((c) => row.values[c.name]),
    blank: columns.map(blankWord),
    state: 'new',
  }
  news.set(row, view)
  return view
}

/** What the database puts where a new row says nothing. */
function blankWord(c: DBColumn): string {
  if (c.generated) return 'generated'
  if (c.default !== null) return 'default'
  return c.nullable ? 'NULL' : 'required'
}

/** The values of a row that a copy of it starts with: all but its key and what the database works out. */
export function duplicate(columns: DBColumn[], cells: ReadonlyArray<string | null | undefined>): Values {
  const values: Values = {}
  for (const [i, c] of columns.entries()) {
    const v = cells[i]
    if (c.generated || v === undefined || (c.pk && c.default !== null)) continue
    values[c.name] = v
  }
  return values
}

/** Rows as a sheet pastes them: tabs between values, one line for each row, the names first. */
export function toSheet(names: string[], rows: Array<ReadonlyArray<string | null | undefined>>): string {
  const cell = (v: string | null | undefined) => (v == null ? '' : /[\t\n"]/.test(v) ? `"${v.replaceAll('"', '""')}"` : v)
  return [names, ...rows].map((r) => r.map(cell).join('\t')).join('\n')
}

/**
 * The values of a sheet's cells, or of rows copied here, by row. Undefined when it is one value, which
 * may well have tabs and lines of its own.
 */
export function fromSheet(text: string, html = ''): string[][] | undefined {
  const t = text.replace(/\r\n?/g, '\n').replace(/\n$/, '')
  // A cell with a tab, a line or a quote in it stands in quotes.
  const cell = /"((?:[^"]|"")*)"(?=[\t\n]|$)|[^\t\n]*/y
  const rows: string[][] = [[]]
  for (let at = 0; ; at++) {
    cell.lastIndex = at
    const [plain, quoted] = cell.exec(t)!
    rows.at(-1)!.push(quoted === undefined ? plain : quoted.replaceAll('""', '"'))
    at = cell.lastIndex
    if (at >= t.length) break
    if (t[at] === '\n') rows.push([])
  }
  const wide = rows[0].length
  if (rows.some((r) => r.length !== wide)) return undefined
  return wide > 1 || html.match(/<tr[\s>]/gi)?.length === rows.length ? rows : undefined
}

/** The cells a sheet lies over from there on, and what it puts in each. */
export const laid = (at: { row: number; col: number }, sheet: string[][]) => sheet.flatMap((line, i) => line.map((value, j) => ({ row: at.row + i, col: at.col + j, value })))

/** Copied rows whose first line has the names of columns, as new rows; undefined when it has not. */
export function newRows(columns: DBColumn[], [names, ...rows]: string[][]): Values[] | undefined {
  if (rows.length === 0 || !names.every((n) => columns.some((c) => c.name === n))) return undefined
  const value = (c: DBColumn, v: string | undefined) => (v !== '' ? v : c.nullable ? null : c.default === null ? '' : undefined)
  return rows.map((r) => duplicate(columns, columns.map((c) => value(c, r[names.indexOf(c.name)]))))
}

/** Rows as a CSV file; NULL is an empty field, an empty text a quoted one. */
export function toCSV(names: string[], rows: Array<ReadonlyArray<string | null | undefined>>): string {
  const field = (v: string | null | undefined) => (v == null ? '' : v === '' || /[",\r\n]|^\s|\s$/.test(v) ? `"${v.replaceAll('"', '""')}"` : v)
  return [names, ...rows].map((r) => r.map(field).join(',') + '\r\n').join('')
}

/** A row as JSON: numbers, booleans and JSON as themselves, digit for digit, the rest as text. */
export function toJSON(columns: Array<{ name: string; kind: string }>, cells: ReadonlyArray<string | null | undefined>): string {
  const parts: string[] = []
  for (const [i, c] of columns.entries()) {
    const v = cells[i]
    if (v === undefined) continue
    const itself = v !== null && ['number', 'boolean', 'json'].includes(c.kind) && valid(v)
    parts.push(`${JSON.stringify(c.name)}:${itself ? v : JSON.stringify(v)}`)
  }
  return prettyJSON(`{${parts.join(',')}}`)!
}

function valid(json: string): boolean {
  try {
    JSON.parse(json)
    return true
  } catch {
    return false
  }
}
