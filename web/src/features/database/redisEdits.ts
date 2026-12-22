import type { RedisKeyDetail } from '@/lib/types'
import { rowId, type RowEdit, type TableEdits } from './edits'
import type { GridColumn, GridRow } from './grid'
import { keyTable } from './redisKeys'

/*
 * What a hash, list, set or sorted set holds is changed like a table's rows, and held with the same
 * edits until it is applied (edits.ts).
 */

/** What one part is called, the columns that say which one it is, and the one that can be changed. */
const SHAPES = {
  hash: { part: 'Field', names: ['field'], value: 'value' },
  // An index alone would name another item once somebody else changed the list.
  list: { part: 'Item', names: ['index', 'value'], value: 'value' },
  set: { part: 'Member', names: ['member'], value: 'member' },
  zset: { part: 'Member', names: ['member'], value: 'score' },
} as const
type Collection = keyof typeof SHAPES

/** Undefined for a string and for a stream, whose entries stay as they were written. */
export const shapeOf = (type: string): (typeof SHAPES)[Collection] | undefined => SHAPES[type as Collection]

/** A collection's name among the held edits. */
export const collectionId = (type: string, hex: string) => `${type} ${hex}`

/** What names a part; undefined when that is bytes, which nobody can type. */
export function partKey(type: string, columns: GridColumn[], cells: GridRow['cells']): Record<string, string> | undefined {
  const names = (shapeOf(type)?.names ?? []).map((n) => [n, cells[columns.findIndex((c) => c.name === n)]])
  return names.length > 0 && names.every(([, v]) => v != null) ? Object.fromEntries(names) : undefined
}

/** What a collection holds, with the changes that wait: what is new comes first. */
export function withEdits(d: RedisKeyDetail, t: TableEdits): GridRow[] {
  const { columns, rows } = keyTable(d)
  const names = columns.map((c) => c.name)
  const added = t.added.map((r): GridRow => ({
    id: `new-${r.id}`,
    state: 'new',
    cells: names.map((n) => r.values[n]),
    // An item goes to the end of its list; a value may be empty, a name and a score may not.
    blank: names.map((n) => (n === 'index' ? 'end' : n === 'value' ? 'empty' : 'required')),
  }))
  const stored = rows.map((row): GridRow => {
    const key = partKey(d.type, columns, row.cells)
    const edit = key && t.rows[rowId(key)]
    if (!edit) return row
    return {
      ...row,
      cells: names.map((n, i) => (n in edit.values ? edit.values[n] : row.cells[i])),
      changed: new Set(names.flatMap((n, i) => (n in edit.values ? [i] : []))),
      state: edit.removed ? 'removed' : undefined,
    }
  })
  return [...added, ...stored]
}

/** A collection's changes as the server writes them: all of them, or none. */
export function toKeyWrite(id: string, t: TableEdits) {
  const [type, key] = id.split(' ') as [Collection, string]
  const {
    part,
    names: [name],
    value,
  } = SHAPES[type]
  const which = (r: RowEdit) => ({ name: r.key[name], ...(type === 'list' && { was: r.key.value }) })
  const changed = Object.values(t.rows).map((r) => (r.removed ? { op: 'remove' as const, ...which(r) } : { op: 'set' as const, ...which(r), value: r.values[value] ?? '' }))
  const added = t.added
    .toSorted((a, b) => a.id - b.id)
    .map((r) => ({ op: 'add' as const, ...(type !== 'list' && { name: r.values[name] ?? '' }), value: r.values[value] ?? '' }))
  if (added.some((a) => a.name === '')) throw new Error(`A new ${part.toLowerCase()} needs a name.`)
  if (type === 'zset' && added.some((a) => a.value === '')) throw new Error('A new member needs a score.')
  return { op: 'edit' as const, key, type, changes: [...changed, ...added] }
}
