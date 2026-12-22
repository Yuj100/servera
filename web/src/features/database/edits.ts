import type { DBChangedRow, DBRowChange } from '@/lib/types'

/*
 * Changes to rows, held in the browser until they are applied together. Everything here gives back a
 * new value, so taking a change back is putting the one before it back.
 */

export type Values = Record<string, string | null>

export interface RowEdit {
  /** The row's primary key, as the database gave it. */
  key: Record<string, string>
  values: Values
  /** What the changed columns held: a change to that is none, and is not saved over anything else. Undefined for a value only a part of which was read. */
  was: Record<string, string | null | undefined>
  removed?: boolean
}

export interface NewRow {
  /** Counts up: the order they were made in, and are applied in. */
  id: number
  /** Only what was typed: the database fills in the rest. */
  values: Values
}

export interface TableEdits {
  /** As they stand in the grid: what was added last is on top. */
  added: NewRow[]
  rows: Record<string, RowEdit>
}

export const NONE: TableEdits = { added: [], rows: {} }

/** A row's own name among the edits: its primary key's values, in the key's order. */
export const rowId = (key: Record<string, string>) => JSON.stringify(Object.values(key))

export function setCell(t: TableEdits, key: Record<string, string>, column: string, value: string | null, was: string | null | undefined): TableEdits {
  const id = rowId(key)
  const row = t.rows[id] ?? { key, values: {}, was: {} }
  const before = column in row.was ? row.was[column] : was
  const { [column]: _value, ...values } = row.values
  const { [column]: _was, ...old } = row.was
  const next = value === before ? { ...row, values, was: old } : { ...row, values: { ...values, [column]: value }, was: { ...old, [column]: before } }
  return { ...t, rows: put(t.rows, id, next) }
}

/** Takes the change of one value back. */
export function putBack(t: TableEdits, key: Record<string, string>, column: string): TableEdits {
  const row = t.rows[rowId(key)]
  if (!row) return t
  const { [column]: _value, ...values } = row.values
  const { [column]: _was, ...was } = row.was
  return { ...t, rows: put(t.rows, rowId(key), { ...row, values, was }) }
}

export function setRemoved(t: TableEdits, key: Record<string, string>, removed: boolean): TableEdits {
  const id = rowId(key)
  const row = t.rows[id] ?? { key, values: {}, was: {} }
  return { ...t, rows: put(t.rows, id, { ...row, removed: removed || undefined }) }
}

/** A row that is as it was is no longer among the edits. */
function put(rows: Record<string, RowEdit>, id: string, row: RowEdit): Record<string, RowEdit> {
  const { [id]: _row, ...rest } = rows
  return row.removed || Object.keys(row.values).length > 0 ? { ...rest, [id]: row } : rest
}

/** Adds rows above the ones there are, in the order given. */
export function addRows(t: TableEdits, ...rows: Values[]): TableEdits {
  const from = Math.max(0, ...t.added.map((r) => r.id)) + 1
  return { ...t, added: [...rows.map((values, i) => ({ id: from + i, values })), ...t.added] }
}

/** A value in a new row; undefined leaves it to the database again. */
export function setNew(t: TableEdits, id: number, column: string, value: string | null | undefined): TableEdits {
  return {
    ...t,
    added: t.added.map((r) => {
      if (r.id !== id) return r
      const { [column]: _value, ...values } = r.values
      return { ...r, values: value === undefined ? values : { ...values, [column]: value } }
    }),
  }
}

export const dropNew = (t: TableEdits, id: number): TableEdits => ({ ...t, added: t.added.filter((r) => r.id !== id) })

/** Takes rows out, the new ones at once; asked for ones that are all taken out already, keeps them after all. */
export function remove(t: TableEdits, added: number[], stored: Array<Record<string, string>>, out = !stored.every((k) => t.rows[rowId(k)]?.removed)): TableEdits {
  return stored.reduce((x, k) => setRemoved(x, k, out), added.reduce(dropNew, t))
}

/** What is left once `done` is in the database: only what was changed while it was being written. */
export function without(t: TableEdits, done: TableEdits): TableEdits {
  const written = new Set(done.added.map((r) => r.id))
  let rows: TableEdits['rows'] = {}
  for (const [id, row] of Object.entries(t.rows)) {
    const last = done.rows[id]
    if (!last) rows = { ...rows, [id]: row }
    else if (!last.removed) {
      const values = Object.fromEntries(Object.entries(row.values).filter(([c, v]) => !(c in last.values) || last.values[c] !== v))
      const was = Object.fromEntries(Object.keys(values).map((c) => [c, c in last.values ? last.values[c] : row.was[c]]))
      rows = put(rows, id, { ...row, values, was })
    }
  }
  return { added: t.added.filter((r) => !written.has(r.id)), rows }
}

/** A row whose change was refused, for somebody changed it since: what it holds now, or that it is gone. */
export interface Met {
  key: Record<string, string>
  gone: boolean
  /** One for each changed value that is another by now. */
  values: Array<{ column: string; theirs: string | null; mine: string | null }>
}

/** Reads the server's answer to `toChanges(t)`. */
export function metBy(t: TableEdits, rows: DBChangedRow[]): Met[] {
  const sent = toChanges(t)
  return rows.flatMap(({ change, gone = false, values = {} }) => {
    const key = sent[change]?.key
    const row = key && t.rows[rowId(key)]
    if (!row) return []
    // A boolean is read as true and false, and answered as t and f.
    const word = (c: string, v: string | null) => (/^(true|false)$/.test(row.was[c] ?? '') ? v === 't' ? 'true' : v === 'f' ? 'false' : v : v)
    return [{ key, gone, values: Object.entries(values).map(([column, v]) => ({ column, theirs: word(column, v), mine: row.values[column] ?? null })) }]
  })
}

/** Leaves what others wrote; a change to a row that is gone goes with it. */
export const keepTheirs = (t: TableEdits, met: Met[]) => met.reduce((x, m) => (m.gone ? drop(x, m.key) : m.values.reduce((y, v) => putBack(y, m.key, v.column), x)), t)

/** Changes what others wrote: the next try is made over that. */
export const overwrite = (t: TableEdits, met: Met[]) =>
  met.reduce((x, m) => {
    if (m.gone) return drop(x, m.key)
    return m.values.reduce((y, v) => setCell(putBack(y, m.key, v.column), m.key, v.column, v.mine, v.theirs), x)
  }, t)

function drop(t: TableEdits, key: Record<string, string>): TableEdits {
  const { [rowId(key)]: _row, ...rows } = t.rows
  return { ...t, rows }
}

/** How many rows are changed, added or removed. */
export const countEdits = (t: TableEdits | undefined) => (t ? t.added.length + Object.keys(t.rows).length : 0)

/** As the server applies them, in one transaction: what is freed comes before what takes its place. */
export function toChanges(t: TableEdits): DBRowChange[] {
  const rows = Object.values(t.rows)
  return [
    ...rows.filter((r) => r.removed).map((r) => ({ op: 'delete' as const, key: r.key })),
    ...rows.filter((r) => !r.removed).map((r) => ({ op: 'update' as const, key: r.key, values: r.values, was: known(r.was) })),
    ...t.added.toSorted((a, b) => a.id - b.id).map((r) => ({ op: 'insert' as const, values: r.values })),
  ]
}

const known = (was: RowEdit['was']) => Object.fromEntries(Object.entries(was).filter((e): e is [string, string | null] => e[1] !== undefined))

/** The server takes this many changes in one transaction. */
export const MOST = 500

/** Every table's edits in one database, by table. */
export type Edits = Record<string, TableEdits>

export const allEdits = (e: Edits) => Object.values(e).reduce((n, t) => n + countEdits(t), 0)

/** Sets one table's edits; a table without any is not kept. */
export function withTable(e: Edits, table: string, t: TableEdits): Edits {
  const { [table]: _table, ...rest } = e
  return countEdits(t) > 0 ? { ...rest, [table]: t } : rest
}
