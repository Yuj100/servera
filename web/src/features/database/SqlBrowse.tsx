import { queryOptions, useQuery, useQueryClient } from '@tanstack/react-query'
import { ArrowUpRight, Copy, CopyPlus, Filter, Maximize2, Pencil, Slash, Trash2, Undo2 } from 'lucide-react'
import { useCallback, useMemo, useRef, useState } from 'react'
import { toast } from 'sonner'
import { Button } from '@/components/ui/Button'
import { EmptyState, PageError } from '@/components/ui/EmptyState'
import { MenuItem, MenuSeparator } from '@/components/ui/Menu'
import { api } from '@/lib/api'
import { copyText } from '@/lib/clipboard'
import { count, pluralize, short } from '@/lib/format'
import { keep, useKept } from '@/lib/kept'
import { keys } from '@/lib/queries'
import type { DBColumn, DBFilter, DBTable } from '@/lib/types'
import { describeBinary } from './binary'
import type { Catalog } from './catalog'
import { ColumnMenu, Filters } from './ColumnMenu'
import { kindOf, naturalWidth, typeChoices } from './columns'
import { copyRead } from './copy'
import { BackLine, Over, Reload, Split, TopLine } from './DataFrame'
import { DataGrid } from './DataGrid'
import { addRows, dropNew, MOST, NONE, putBack, rowId, setCell, setNew, setRemoved, type TableEdits, type Values } from './edits'
import { sameValue, withFilter, type Sort } from './filters'
import { spanOf, type GridColumn, type GridEditing, type GridHandle, type GridRow, type Spot } from './grid'
import type { HeldEdits } from './held'
import { LoadingRows } from './Loading'
import { NameList } from './NameList'
import { tableId, useNarrow, type DataPlace } from './place'
import { refusal } from './problem'
import { RowPage, type FieldEditing } from './RowPage'
import { cutOf, duplicate, keyOf, newRows, newRowView, PAGE, plain, rowView, toJSON, toSheet, wholeOf } from './rowView'
import { useRows } from './useRows'

const NOTHING: DBFilter[] = []

/** A first table, as each of them writes it. */
const FIRST = {
  postgres: 'create table notes (\n  id bigint generated always as identity primary key,\n  text text not null,\n  created_at timestamptz not null default now()\n)',
  mysql: 'create table notes (\n  id bigint auto_increment primary key,\n  text text not null,\n  created_at timestamp not null default current_timestamp\n)',
}

interface Of {
  projectId: string
  serviceId: string
  envId: string
}

/** Where a table's order and conditions are kept while the window is open. */
const sortKey = (o: Of, table: string) => `sort:${o.serviceId}:${o.envId}:${table}`
const filtersKey = (o: Of, table: string) => `filters:${o.serviceId}:${o.envId}:${table}`

/** Browse, for PostgreSQL, MySQL and MariaDB: the tables, and the rows of the one that is open. */
export function SqlBrowse({ of, engine, place, held, catalog, canEdit, onQuery }: { of: Of; engine: keyof typeof FIRST; place: DataPlace; held: HeldEdits; catalog: Catalog | undefined; canEdit: boolean; /** Goes to Query with this in the editor. */ onQuery: (text: string) => void }) {
  const { serviceId, envId } = of
  const narrow = useNarrow()
  const tables = useQuery({ queryKey: keys.dbTables(serviceId, envId), queryFn: () => api.dbTables(serviceId, envId) })
  const named = (id: string | undefined) => tables.data?.find((t) => tableId(t) === id)
  const open = named(place.open) ?? (narrow ? undefined : (named(place.last) ?? tables.data?.[0]))
  const edited = useMemo(() => new Set(Object.keys(held.edits)), [held.edits])

  if (tables.isError && !tables.data) return <PageError className="h-full" title="The tables could not be read" message={refusal(tables.error)} onRetry={() => void tables.refetch()} />
  if (tables.data?.length === 0) {
    return (
      <EmptyState
        className="h-full"
        title="No tables yet"
        action={
          canEdit && (
            <Button size="lg" variant="primary" onClick={() => onQuery(FIRST[engine])}>
              Create Table
            </Button>
          )
        }
      />
    )
  }
  return (
    <Split list={<NameList label="Tables" find="Find a table" projectId={of.projectId} tables={tables.data} open={open && tableId(open)} edited={edited} />}>
      {open && <Rows key={tableId(open)} of={of} table={open} place={place} held={held} catalog={catalog} canEdit={canEdit} narrow={narrow} />}
    </Split>
  )
}

function Rows({ of, table, place, held, catalog, canEdit, narrow }: { of: Of; table: DBTable; place: DataPlace; held: HeldEdits; catalog: Catalog | undefined; canEdit: boolean; narrow: boolean }) {
  const { serviceId, envId } = of
  const id = tableId(table)
  const qc = useQueryClient()
  const grid = useRef<GridHandle>(null)
  const [sort, setSort] = useKept<Sort | undefined>(sortKey(of, id), undefined)
  const [filters, setFilters] = useKept<DBFilter[]>(filtersKey(of, id), NOTHING)
  const [reading, setReading] = useState<number | null>(null)
  const { first, pages, rows, sure, waiting, busy, problem, show } = useRows({ serviceId, envId, table: id, sort, filters })

  const columns = first.data?.columns
  const { edits, change } = held
  const mine = edits[id] ?? NONE
  const added = mine.added
  const keyed = !!columns?.some((c) => c.pk)
  // Rows can be added to any table; one without a primary key has no way to name the row to change.
  const canAdd = canEdit && (table.kind === 'table' || table.kind === 'partitioned')
  const canChange = canAdd && keyed

  const look = useMemo<GridColumn[]>(() => (columns ?? []).map((c) => ({ name: c.name, type: c.type, kind: kindOf(c.type), end: kindOf(c.type) === 'number' })), [columns])
  // The widths the table opened with; another order or filter does not move its columns.
  const [natural, setNatural] = useState<{ names: string; widths: number[] }>()
  const names = columns?.map((c) => c.name).join('\n')
  if (columns && names !== undefined && natural?.names !== names) {
    setNatural({ names, widths: columns.map((c, i) => naturalWidth(c.name, c.type, kindOf(c.type) === 'binary' ? ['0'.repeat(22)] : first.data!.rows.map((r) => r[i]))) })
  }
  const choicesOf = useCallback((c: DBColumn) => (kindOf(c.type) === 'boolean' ? ['true', 'false'] : (typeChoices(c.type) ?? catalog?.choices.get(c.type))), [catalog])

  const count_ = added.length + rows
  /** The row as the database has it, and where it stands on its page. */
  const stored = (index: number) => {
    const at = index - added.length
    const page = pages.get(Math.floor(at / PAGE))
    const cells = at < 0 ? undefined : page?.rows[at % PAGE]
    return page && cells ? { page, cells, at: at % PAGE } : undefined
  }
  const rowAt = (index: number): GridRow | undefined => {
    if (!columns) return undefined
    if (index < added.length) return newRowView(columns, added[index])
    const s = stored(index)
    if (!s) return undefined
    const key = keyOf(columns, s.cells)
    return rowView(key ? rowId(key) : String(index), columns, s.cells, cutOf(s.page, s.at), key && mine.rows[rowId(key)])
  }

  /** One changed value: of a new row, or of a stored one, whose shortened value `was` replaces. */
  const put = (t: TableEdits, index: number, col: number, value: string | null, was?: string | null) => {
    const { name } = columns![col]
    if (index < added.length) return setNew(t, added[index].id, name, value)
    const s = stored(index)
    const key = s && keyOf(columns!, s.cells)
    return key ? setCell(t, key, name, value, was === undefined ? s.cells[col] : was) : t
  }
  const set = (index: number, col: number, value: string | null, was?: string | null) => {
    const c = columns![col]
    // Nothing typed into a number or a date is no value; into a text it is an empty one.
    change(id, (t) => put(t, index, col, value === '' && c.nullable && kindOf(c.type) !== 'text' ? null : value, was))
  }
  /** Gives a value back as the database has it; in a new row it is left to the database again. */
  const reset = (index: number, col: number) => {
    const c = columns![col]
    if (index < added.length) return change(id, (t) => setNew(t, added[index].id, c.name, undefined))
    const s = stored(index)
    const key = s && keyOf(columns!, s.cells)
    if (key) change(id, (t) => putBack(t, key, c.name))
  }
  const remove = ([from, to]: [number, number], out?: boolean) => {
    const gone: number[] = []
    const keysOf: Array<Record<string, string>> = []
    for (let i = from; i <= to; i++) {
      if (i < added.length) gone.push(added[i].id)
      else {
        const s = stored(i)
        const key = s && keyOf(columns!, s.cells)
        if (key) keysOf.push(key)
      }
    }
    const all = keysOf.every((k) => mine.rows[rowId(k)]?.removed)
    change(id, (t) => {
      const kept = gone.reduce(dropNew, t)
      return canChange ? keysOf.reduce((x, k) => setRemoved(x, k, out ?? !all), kept) : kept
    })
  }
  const begin = (values: Values) => {
    change(id, (t) => addRows(t, values))
    // The first column a person fills in is where typing starts.
    const col = Math.max(0, columns!.findIndex((c) => !c.generated && c.default === null))
    if (narrow) setReading(0)
    else setTimeout(() => grid.current?.select({ row: 0, col }, true))
  }

  const nullable = (col: number) => !!columns?.[col]?.nullable
  const can = (index: number, col: number) => {
    const c = columns?.[col]
    if (!c || c.generated) return false
    if (index < added.length) return canAdd
    const row = rowAt(index)
    if (!canChange || !row || row.state === 'removed') return false
    const v = row.cells[col]
    return !(v && kindOf(c.type) === 'binary' && describeBinary(v, row.cut?.has(col)))
  }
  /** A sheet's values go over the cells from there on; rows that came with their names are new ones. */
  const paste = (at: { row: number; col: number } | null, sheet: string[][]) => {
    if (sheet.length > MOST) return void toast.error(`Paste at most ${count(MOST)} rows at once`)
    const fresh = newRows(columns!, sheet)
    if (fresh) {
      change(id, (t) => addRows(t, ...fresh))
      return grid.current?.select({ row: 0, col: 0 })
    }
    if (!at) return
    // Rows past the end, and ones that were never scrolled to, have no cell to put a value in.
    const fits = sheet.filter((_, i) => rowAt(at.row + i)).length
    change(id, (t) => {
      let next = t
      for (const [i, line] of sheet.entries()) {
        for (const [j, v] of line.entries()) if (can(at.row + i, at.col + j)) next = put(next, at.row + i, at.col + j, v === '' && nullable(at.col + j) ? null : v)
      }
      return next
    })
    if (fits < sheet.length) toast.error(`${pluralize(sheet.length - fits, 'row')} did not fit`)
  }
  const editing: GridEditing | undefined = canAdd ? { can, set, nullable, choices: (col) => choicesOf(columns![col]), remove, paste } : undefined

  const filterBy = (f: DBFilter) => setFilters(withFilter(filters, f))
  const reload = () => void qc.invalidateQueries({ queryKey: keys.database(serviceId, envId) })
  const reference = (col: number, value: string) => {
    const to = columns && catalog?.refs.get(`${id}.${columns[col].name}`)
    if (!to) return undefined
    return {
      label: `Open ${to.table.replace(/^public\./, '')}`,
      open: () => {
        keep(filtersKey(of, to.table), [{ c: to.column, op: 'eq', v: value }] satisfies DBFilter[])
        place.go({ view: 'browse', open: to.table }, true)
      },
    }
  }

  /** The rows of a selection that are here; the ones that were never scrolled to are not. */
  const span = ([from, to]: [number, number]) => {
    const some: number[] = []
    for (let i = from; i <= to; i++) if (rowAt(i)) some.push(i)
    return some
  }
  /** A row's values, the ones a page shortens read whole. */
  const whole = async (index: number): Promise<GridRow['cells']> => {
    const row = rowAt(index)!
    const s = stored(index)
    if (!s || !row.cut?.size) return row.cells
    const read = wholeOf(s.cells, await qc.fetchQuery(rowQuery(of, id, columns!, s.cells, { offset: index - added.length, sort, filters })))
    if (!read) throw new Error('Another row stands there by now')
    return row.cells.map((v, i) => (row.cut!.has(i) ? read[i] : v))
  }
  const copyOf = (at: number[], write: (rows: Array<GridRow['cells']>) => string, what: string, cut = at.some((i) => !!rowAt(i)?.cut?.size)) =>
    void (cut ? copyRead(Promise.all(at.map(whole)).then(write), what) : copyText(write(at.map((i) => rowAt(i)!.cells)), what))
  const copyRows = (at: number[]) => copyOf(at, (rows) => toSheet(look.map((c) => c.name), rows), pluralize(at.length, 'row'))
  const copyJSON = (index: number) => copyOf([index], ([r]) => toJSON(look, r), 'Row')
  const copy = (spot: Spot) => {
    if (spot.to !== undefined) return copyRows(span(spanOf(spot)))
    const row = rowAt(spot.row)
    if (row?.cells[spot.col] != null) copyOf([spot.row], ([r]) => r[spot.col]!, 'Value', !!row.cut?.has(spot.col))
  }

  const again = async (index: number) => {
    try {
      begin(duplicate(columns!, await whole(index)))
    } catch {
      toast.error('The row could not be read')
    }
  }
  const removable = (index: number) => index < added.length || canChange
  const menu = (spot: Spot) => {
    if (spot.to !== undefined) {
      const at = span(spanOf(spot))
      return (
        <>
          <MenuItem icon={<Copy />} onSelect={() => copyRows(at)}>
            Copy {pluralize(at.length, 'Row')}
          </MenuItem>
          {canChange && (
            <MenuItem icon={<Trash2 />} danger onSelect={() => remove(spanOf(spot), true)}>
              Delete {pluralize(at.length, 'Row')}
            </MenuItem>
          )}
        </>
      )
    }
    const row = rowAt(spot.row)
    const value = row?.cells[spot.col]
    const c = columns![spot.col]
    const to = value ? reference(spot.col, value) : undefined
    return (
      <>
        {to && (
          <MenuItem icon={<ArrowUpRight />} onSelect={to.open}>
            {to.label}
          </MenuItem>
        )}
        {can(spot.row, spot.col) && !row?.cut?.has(spot.col) && (
          <MenuItem icon={<Pencil />} onSelect={() => setTimeout(() => grid.current?.select(spot, true))}>
            Edit
          </MenuItem>
        )}
        {row?.changed?.has(spot.col) && (
          <MenuItem icon={<Undo2 />} onSelect={() => reset(spot.row, spot.col)}>
            Put Back
          </MenuItem>
        )}
        {value != null && (
          <MenuItem icon={<Copy />} onSelect={() => copy(spot)}>
            Copy Value
          </MenuItem>
        )}
        {value !== undefined && row?.state !== 'new' && !row?.cut?.has(spot.col) && (
          <MenuItem icon={<Filter />} onSelect={() => filterBy(sameValue(c.name, value))}>
            Filter by This Value
          </MenuItem>
        )}
        {editing && value !== null && c.nullable && !c.generated && row?.state !== 'removed' && (row?.state === 'new' || canChange) && (
          <MenuItem icon={<Slash />} onSelect={() => set(spot.row, spot.col, null)}>
            Set to NULL
          </MenuItem>
        )}
        <MenuSeparator />
        <MenuItem icon={<Maximize2 />} onSelect={() => setReading(spot.row)}>
          Open Row
        </MenuItem>
        <RowItems
          state={row?.state}
          onCopy={() => copyJSON(spot.row)}
          onDuplicate={canAdd ? () => void again(spot.row) : undefined}
          onRemove={removable(spot.row) ? () => remove([spot.row, spot.row]) : undefined}
        />
      </>
    )
  }

  const shownFilters = (
    <Filters
      filters={filters}
      kindOf={(n) => kindOf(columns?.find((c) => c.name === n)?.type)}
      choicesOf={(n) => {
        const c = columns?.find((x) => x.name === n)
        return c && choicesOf(c)
      }}
      onChange={setFilters}
      className={narrow ? 'px-5 pb-2.5' : undefined}
    />
  )
  const total = first.data && (rows < 100_000 || sure ? count(rows) : short(rows))
  const words = total && `${sure ? '' : filters.length > 0 || first.data!.total < 0 ? 'more than ' : 'about '}${total} ${rows === 1 ? 'row' : 'rows'}`

  return (
    <div className="flex h-full flex-col">
      <TopLine>
        {narrow && <BackLine label="Tables" name={table.name} onBack={() => place.go({ view: 'browse' })} />}
        {!narrow && shownFilters}
        <span className="min-w-0 flex-1" />
        {words && !waiting && <span className="shrink-0 px-2 text-caption text-fg-muted tabular-nums animate-fade-in">{words}</span>}
        {!narrow && <Reload busy={busy} onReload={reload} />}
        {canAdd && (columns || !problem) && (
          // It looks the same while the rows are on their way: the line does not blink with every table.
          <Button className="ml-1 disabled:opacity-100" disabled={!columns} onClick={() => begin({})}>
            Add Row
          </Button>
        )}
      </TopLine>
      {narrow && filters.length > 0 && shownFilters}
      <div className="min-h-0 flex-1">
        {columns && natural ? (
          <DataGrid
            ref={grid}
            label={table.name}
            columns={look}
            natural={natural.widths}
            widthsKey={`servera.db-widths.${serviceId}.${id}`}
            count={count_}
            rowAt={rowAt}
            sort={sort && { col: columns.findIndex((c) => c.name === sort.column), desc: sort.desc }}
            head={(col, close) => (
              <ColumnMenu
                facts={facts(columns[col])}
                name={columns[col].name}
                kind={look[col].kind}
                choices={choicesOf(columns[col])}
                sort={sort}
                onSort={(s) => {
                  close()
                  setSort(s)
                }}
                onFilter={(f) => {
                  close()
                  filterBy(f)
                }}
              />
            )}
            menu={menu}
            edit={editing}
            dim={waiting}
            top={`${sort?.column} ${sort?.desc} ${JSON.stringify(filters)}`}
            onRange={show}
            onOpen={setReading}
            onCopy={copy}
            empty={
              filters.length > 0 ? (
                <EmptyState title="No row matches" action={<Button onClick={() => setFilters(NOTHING)}>Clear Filters</Button>} />
              ) : (
                <EmptyState title="No rows yet" />
              )
            }
          />
        ) : problem ? (
          <PageError className="h-full" title={`${table.name} could not be read`} message={refusal(problem)} onRetry={reload} />
        ) : (
          <LoadingRows />
        )}
      </div>
      {reading !== null && columns && (
        <Over>
          <OpenRow
            of={of}
            table={table}
            columns={columns}
            look={look}
            row={rowAt(reading)}
            stored={stored(reading)?.cells}
            position={{ offset: reading - added.length, sort, filters }}
            onStep={{ previous: reading > 0 ? () => setReading(reading - 1) : undefined, next: reading < count_ - 1 ? () => setReading(reading + 1) : undefined }}
            menu={
              <RowItems
                state={rowAt(reading)?.state}
                onCopy={() => copyJSON(reading)}
                onDuplicate={canAdd ? () => void again(reading) : undefined}
                onRemove={removable(reading) ? () => remove([reading, reading]) : undefined}
              />
            }
            edit={canAdd ? { can: (c) => can(reading, c) || (canChange && reading >= added.length && !columns[c].generated), set: (c, v, was) => set(reading, c, v, was), reset: (c) => reset(reading, c), nullable, choices: (c) => choicesOf(columns[c]) } : undefined}
            refersTo={reference}
            onClose={() => {
              setReading(null)
              if (reading < count_) grid.current?.select({ row: reading, col: 0 })
            }}
          />
        </Over>
      )}
    </div>
  )
}

/** What can be done with a whole row. */
function RowItems({ state, onCopy, onDuplicate, onRemove }: { state: GridRow['state']; onCopy: () => void; onDuplicate?: () => void; onRemove?: () => void }) {
  return (
    <>
      <MenuItem icon={<Copy />} onSelect={onCopy}>
        Copy as JSON
      </MenuItem>
      {onDuplicate && (
        <MenuItem icon={<CopyPlus />} onSelect={onDuplicate}>
          Duplicate
        </MenuItem>
      )}
      {onRemove && (
        <>
          <MenuSeparator />
          <MenuItem icon={state === 'removed' ? <Undo2 /> : <Trash2 />} danger={state !== 'removed'} onSelect={onRemove}>
            {state === 'removed' ? 'Put Back' : 'Delete Row'}
          </MenuItem>
        </>
      )}
    </>
  )
}

/** What a column is, beside its name: "bigint · primary key". */
function facts(c: DBColumn): string {
  return [c.type, c.pk && 'primary key', !c.nullable && !c.pk && 'not NULL', c.generated ? 'generated' : c.default !== null && `default ${c.default}`].filter(Boolean).join(' · ')
}

/** Where a row stands among the ones that are shown. */
interface Position {
  offset: number
  sort: Sort | undefined
  filters: DBFilter[]
}

/** One row with every value whole: by its key, or, in a table without one, by where it stands. */
function rowQuery({ serviceId, envId }: Of, table: string, columns: DBColumn[], stored: ReadonlyArray<string | null> | undefined, { offset, sort, filters }: Position) {
  const key = stored && keyOf(columns, stored)
  return queryOptions({
    queryKey: keys.dbRow(serviceId, envId, table, key ?? { '#': String(offset) }),
    queryFn: () =>
      api
        .dbRows(serviceId, envId, {
          table,
          limit: 1,
          full: true,
          count: false,
          ...(key ? { filters: Object.entries(key).map(([c, v]) => ({ c, op: 'eq' as const, v })) } : { offset, sort: sort?.column, desc: sort?.desc, filters }),
        })
        .then(plain),
  })
}

/** One row of the table, with the values the page shortened read whole first. */
function OpenRow({
  of,
  table,
  columns,
  look,
  row,
  stored,
  position,
  onStep,
  menu,
  edit,
  refersTo,
  onClose,
}: {
  of: Of
  table: DBTable
  columns: DBColumn[]
  look: GridColumn[]
  row: GridRow | undefined
  stored: ReadonlyArray<string | null> | undefined
  position: Position
  onStep: { previous?: () => void; next?: () => void }
  menu: React.ReactNode
  edit?: Omit<FieldEditing, 'set'> & { set: (col: number, value: string | null, was?: string | null) => void }
  refersTo: (col: number, value: string) => { label: string; open: () => void } | undefined
  onClose: () => void
}) {
  const id = tableId(table)
  const key = stored && keyOf(columns, stored)
  const cut = !!row?.cut && row.cut.size > 0
  const full = useQuery({ ...rowQuery(of, id, columns, stored, position), enabled: cut && !!stored })
  const cells = stored && full.data && wholeOf(stored, full.data)
  const name = row?.state === 'new' ? 'New Row' : key ? Object.values(key).join(', ') : count(position.offset + 1)
  return (
    <RowPage
      title={
        <>
          <span className="font-normal text-fg-muted">{table.name}</span> {name}
        </>
      }
      columns={look}
      row={row}
      whole={cut ? { cells, failed: full.isError || (full.isSuccess && !cells) } : undefined}
      onStep={onStep}
      menu={menu}
      edit={edit && { ...edit, set: (col, v) => edit.set(col, v, cells?.[col]) }}
      refersTo={refersTo}
      onClose={onClose}
    />
  )
}
