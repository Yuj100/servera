import { Copy, Maximize2, Pencil, Trash2, Undo2 } from 'lucide-react'
import { useImperativeHandle, useMemo, useRef, useState, type Ref } from 'react'
import { toast } from 'sonner'
import { EmptyState } from '@/components/ui/EmptyState'
import { MenuItem, MenuSeparator } from '@/components/ui/Menu'
import { copyText } from '@/lib/clipboard'
import { count, pluralize } from '@/lib/format'
import type { DBColumn, RedisKeyDetail } from '@/lib/types'
import { naturalWidth } from './columns'
import { Over } from './DataFrame'
import { DataGrid } from './DataGrid'
import { addRows, MOST, NONE, putBack, remove as removeRows, setCell, setNew, type TableEdits } from './edits'
import { spanOf, type GridEditing, type GridHandle, type Spot } from './grid'
import type { HeldEdits } from './held'
import { collectionId, partKey, shapeOf, withEdits } from './redisEdits'
import { keyTable } from './redisKeys'
import { RowPage } from './RowPage'
import { laid, newRows, toJSON, toSheet } from './rowView'

/** Fields, items, members or entries, in the grid the tables have, and changed there the same way. */
export function RedisCollection({
  ref,
  d,
  hex,
  address,
  held,
  canEdit,
  narrow,
}: {
  /** Adds one, and starts typing in it. */
  ref: Ref<{ add: () => void }>
  d: RedisKeyDetail
  hex: string
  address: string
  held: HeldEdits
  canEdit: boolean
  narrow: boolean
}) {
  const grid = useRef<GridHandle>(null)
  const [reading, setReading] = useState<number | null>(null)
  const shape = shapeOf(d.type)
  const canChange = canEdit && !!shape
  const id = collectionId(d.type, hex)
  const edits = held.edits[id] ?? NONE
  const { change } = held
  const { columns, stored, natural } = useMemo(() => {
    const { columns, rows } = keyTable(d)
    return { columns, stored: rows, natural: columns.map((c, i) => naturalWidth(c.name, undefined, rows.slice(0, 200).map((r) => r.cells[i] ?? r.blank?.[i]))) }
  }, [d])
  const rows = useMemo(() => withEdits(d, edits), [d, edits])
  const fresh = edits.added

  const keyOf = (row: number) => partKey(d.type, columns, stored[row - fresh.length].cells)
  const can = (row: number, col: number) => {
    const r = rows[row]
    const name = columns[col]?.name
    if (!r || r.state === 'removed' || name === 'index') return false
    return r.state === 'new' || (name === shape?.value && !!keyOf(row) && r.cells[col] !== undefined)
  }
  const put = (t: TableEdits, row: number, col: number, value: string) => {
    if (row < fresh.length) return setNew(t, fresh[row].id, columns[col].name, value)
    return setCell(t, keyOf(row)!, columns[col].name, value, stored[row - fresh.length].cells[col]!)
  }
  const set = (row: number, col: number, value: string | null) => change(id, (t) => put(t, row, col, value ?? ''))
  const reset = (row: number, col: number) =>
    change(id, (t) => (row < fresh.length ? setNew(t, fresh[row].id, columns[col].name, undefined) : putBack(t, keyOf(row)!, columns[col].name)))
  const removable = (row: number) => canChange && (row < fresh.length || !!keyOf(row))
  const remove = ([from, to]: [number, number], out?: boolean) => {
    const at = rows.map((_, i) => i).slice(from, to + 1).filter(removable)
    change(id, (t) => removeRows(t, at.filter((i) => i < fresh.length).map((i) => fresh[i].id), at.filter((i) => i >= fresh.length).map((i) => keyOf(i)!), out))
  }
  /** Rows copied with their names are new ones; other values go over the cells from there on. */
  const paste = (at: { row: number; col: number } | null, sheet: string[][]) => {
    if (sheet.length > MOST) return void toast.error(`Paste at most ${count(MOST)} rows at once`)
    const table = columns.map((c): DBColumn => ({ name: c.name, type: 'text', nullable: false, default: null, pk: false, generated: c.name === 'index' }))
    const more = newRows(table, sheet)
    if (more) {
      change(id, (t) => addRows(t, ...more))
      return grid.current?.select({ row: 0, col: 0 })
    }
    if (!at) return
    change(id, (t) => laid(at, sheet).reduce((x, c) => (can(c.row, c.col) ? put(x, c.row, c.col, c.value) : x), t))
    const over = at.row + sheet.length - rows.length
    if (over > 0) toast.error(`${pluralize(over, 'row')} did not fit`)
  }
  const editing: GridEditing | undefined = canChange ? { can, set, nullable: () => false, choices: () => undefined, remove, paste } : undefined

  useImperativeHandle(ref, () => ({
    add: () => {
      change(id, (t) => addRows(t, {}))
      if (narrow) setReading(0)
      else setTimeout(() => grid.current?.select({ row: 0, col: columns.findIndex((c) => c.name !== 'index') }, true))
    },
  }))

  const copy = (spot: Spot) => {
    if (spot.to !== undefined) {
      const [from, to] = spanOf(spot)
      const some = rows.slice(from, to + 1)
      return void copyText(toSheet(columns.map((c) => c.name), some.map((r) => r.cells)), pluralize(some.length, 'row'))
    }
    const v = rows[spot.row]?.cells[spot.col]
    if (v != null) void copyText(v, 'Value')
  }
  const menu = (spot: Spot) => {
    const several = spot.to !== undefined
    const [from, to] = spanOf(spot)
    const row = rows[spot.row]
    const out = !several && row?.state === 'removed'
    return (
      <>
        {canChange && !several && can(spot.row, spot.col) && (
          <MenuItem icon={<Pencil />} onSelect={() => setTimeout(() => grid.current?.select(spot, true))}>
            Edit
          </MenuItem>
        )}
        {!several && row?.changed?.has(spot.col) && (
          <MenuItem icon={<Undo2 />} onSelect={() => reset(spot.row, spot.col)}>
            Put Back
          </MenuItem>
        )}
        <MenuItem icon={<Copy />} onSelect={() => copy(spot)}>
          {several ? `Copy ${pluralize(to - from + 1, 'Row')}` : 'Copy Value'}
        </MenuItem>
        {!several && (
          <MenuItem icon={<Maximize2 />} onSelect={() => setReading(spot.row)}>
            Open Row
          </MenuItem>
        )}
        {canChange && (several || removable(spot.row)) && (
          <>
            <MenuSeparator />
            <MenuItem icon={out ? <Undo2 /> : <Trash2 />} danger={!out} onSelect={() => remove([from, to], several || undefined)}>
              {out ? 'Put Back' : `Delete ${several ? pluralize(to - from + 1, shape.part) : shape.part}`}
            </MenuItem>
          </>
        )}
      </>
    )
  }

  const row = reading === null ? undefined : rows[reading]
  const named = columns.findIndex((c) => c.name === shape?.names[0])
  return (
    <>
      <DataGrid
        ref={grid}
        label={address}
        columns={columns}
        natural={natural}
        count={rows.length}
        rowAt={(i) => rows[i]}
        menu={menu}
        edit={editing}
        onOpen={setReading}
        onCopy={copy}
        empty={<EmptyState title="Nothing in it" />}
      />
      {reading !== null && (
        <Over>
          <RowPage
            title={
              <>
                <span className="font-mono text-body font-normal text-fg-muted">{address}</span> {row?.state === 'new' ? `New ${shape?.part}` : row?.cells[Math.max(0, named)]}
              </>
            }
            columns={columns}
            row={row}
            onStep={{ previous: reading > 0 ? () => setReading(reading - 1) : undefined, next: reading < rows.length - 1 ? () => setReading(reading + 1) : undefined }}
            menu={
              row && (
                <>
                  <MenuItem icon={<Copy />} onSelect={() => void copyText(toJSON(columns, row.cells), 'Row')}>
                    Copy as JSON
                  </MenuItem>
                  {removable(reading) && (
                    <>
                      <MenuSeparator />
                      <MenuItem icon={row.state === 'removed' ? <Undo2 /> : <Trash2 />} danger={row.state !== 'removed'} onSelect={() => remove([reading, reading])}>
                        {row.state === 'removed' ? 'Put Back' : `Delete ${shape?.part}`}
                      </MenuItem>
                    </>
                  )}
                </>
              )
            }
            edit={canChange ? { can: (c) => can(reading, c), set: (c, v) => set(reading, c, v), reset: (c) => reset(reading, c), nullable: () => false, choices: () => undefined } : undefined}
            onClose={() => {
              setReading(null)
              if (reading < rows.length) grid.current?.select({ row: reading, col: 0 })
            }}
          />
        </Over>
      )}
    </>
  )
}
