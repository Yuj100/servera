import { useMutation, useQueryClient } from '@tanstack/react-query'
import { Brush, Copy, SquareTerminal, Table2 } from 'lucide-react'
import { Fragment, useMemo, useRef, useState } from 'react'
import { toast } from 'sonner'
import { Closer } from '@/components/Closer'
import { Page } from '@/components/Page'
import { Group, Row } from '@/components/Pane'
import { Button } from '@/components/ui/Button'
import { ConfirmDialog } from '@/components/ui/ConfirmDialog'
import { EmptyState } from '@/components/ui/EmptyState'
import { MenuItem } from '@/components/ui/Menu'
import { api } from '@/lib/api'
import { copyText } from '@/lib/clipboard'
import { bytes, pluralize } from '@/lib/format'
import { keys } from '@/lib/queries'
import type { PGHealth } from '@/lib/types'
import { SortItems } from './ColumnMenu'
import { naturalWidth } from './columns'
import { Over } from './DataFrame'
import { DataGrid } from './DataGrid'
import { spanOf, type GridHandle, type GridRow, type Spot } from './grid'
import { dropIndex, inOrder, type List } from './health'
import type { DataPlace } from './place'
import { refusal } from './problem'
import { Refused } from './Refused'
import { RowPage } from './RowPage'
import { toSheet } from './rowView'

interface Of {
  serviceId: string
  envId: string
}

/** Tables, queries or commands with all their numbers, in the grid the rows have, by any of them. */
export function HealthList({
  of,
  list,
  name,
  canVacuum,
  place,
  onQuery,
  onClose,
}: {
  of: Of
  list: List
  name: string
  canVacuum: boolean
  place: DataPlace
  onQuery: (text: string) => void
  onClose: () => void
}) {
  const [sort, setSort] = useState(list.sort)
  const [reading, setReading] = useState<number | null>(null)
  const grid = useRef<GridHandle>(null)
  const vacuum = useVacuum(of)
  const { columns } = list
  const rows = useMemo(() => inOrder(list, sort), [list, sort])
  // A list is as wide as its first numbers; new ones every half a minute do not move its columns.
  const [natural] = useState(() => columns.map((c, i) => naturalWidth(c.name, undefined, list.rows.map((r) => r.cells[i]))))
  const rowAt = (i: number): GridRow | undefined => rows[i] && { id: rows[i].id, cells: rows[i].cells }
  const open = name === 'tables' ? (i: number) => place.go({ view: 'browse', open: rows[i].id }, true) : name === 'queries' ? setReading : undefined
  const copy = (spot: Spot) => {
    if (spot.to === undefined) return void copyText(rows[spot.row].cells[spot.col], 'Value')
    const [from, to] = spanOf(spot)
    const some = rows.slice(from, to + 1)
    void copyText(toSheet(columns.map((c) => c.name), some.map((r) => r.cells)), pluralize(some.length, 'row'))
  }
  const asked = (i: number) => (
    <>
      <MenuItem icon={<SquareTerminal />} onSelect={() => onQuery(rows[i].id)}>
        Open in Query
      </MenuItem>
      <MenuItem icon={<Copy />} onSelect={() => void copyText(rows[i].id, 'Query')}>
        Copy Query
      </MenuItem>
    </>
  )
  const back = () => {
    if (reading === null) return onClose()
    setReading(null)
    grid.current?.select({ row: reading, col: 0 })
  }
  return (
    <Over>
      <Closer title={list.title} onClose={back}>
        <DataGrid
          ref={grid}
          label={list.title}
          columns={columns}
          natural={natural}
          count={rows.length}
          rowAt={rowAt}
          sort={{ col: columns.findIndex((c) => c.name === sort.column), desc: sort.desc }}
          head={(col, close) => (
            <SortItems
              name={columns[col].name}
              sort={sort}
              onSort={(s) => {
                close()
                setSort(s ?? list.sort)
              }}
            />
          )}
          onOpen={open}
          opens={`Open ${columns[0].name}`}
          onCopy={copy}
          menu={(spot) =>
            spot.to !== undefined ? (
              <MenuItem icon={<Copy />} onSelect={() => copy(spot)}>
                Copy {pluralize(spanOf(spot)[1] - spanOf(spot)[0] + 1, 'Row')}
              </MenuItem>
            ) : name === 'queries' ? (
              asked(spot.row)
            ) : (
              <>
                {name === 'tables' && (
                  <MenuItem icon={<Table2 />} onSelect={() => open?.(spot.row)}>
                    Open {columns[0].name}
                  </MenuItem>
                )}
                {name === 'tables' && canVacuum && (
                  <MenuItem icon={<Brush />} onSelect={() => vacuum(rows[spot.row].id, rows[spot.row].cells[0])}>
                    Vacuum
                  </MenuItem>
                )}
                <MenuItem icon={<Copy />} onSelect={() => copy(spot)}>
                  Copy Value
                </MenuItem>
              </>
            )
          }
          empty={<EmptyState title="Nothing here" />}
        />
      </Closer>
      {reading !== null && rows[reading] && (
        <RowPage
          title={`Query ${reading + 1}`}
          columns={columns}
          row={rowAt(reading)}
          onStep={{ previous: reading > 0 ? () => setReading(reading - 1) : undefined, next: reading < rows.length - 1 ? () => setReading(reading + 1) : undefined }}
          menu={asked(reading)}
          onClose={back}
        />
      )}
    </Over>
  )
}

/** Vacuums one table, and says so when it is done: a large one takes minutes. */
function useVacuum({ serviceId, envId }: Of) {
  const qc = useQueryClient()
  return (table: string, name: string) =>
    void toast.promise(
      api.dbAction(serviceId, envId, 'vacuum', table).finally(() => void qc.invalidateQueries({ queryKey: keys.dbHealth(serviceId, envId) })),
      { loading: `Vacuuming ${name}…`, success: `${name} was vacuumed`, error: refusal },
    )
}

/** The indexes no query has used, each with the way to take it out. */
export function UnusedIndexes({ of, indexes, canDrop, place, onClose }: { of: Of; indexes: PGHealth['unusedIndexes']; canDrop: boolean; place: DataPlace; onClose: () => void }) {
  const qc = useQueryClient()
  const [dropping, setDropping] = useState<PGHealth['unusedIndexes'][number]>()
  const drop = useMutation({
    meta: { silent: true },
    mutationFn: (i: PGHealth['unusedIndexes'][number]) => api.dbQuery(of.serviceId, of.envId, { query: dropIndex(i), write: true }),
    onSuccess: async () => {
      await qc.invalidateQueries({ queryKey: keys.dbHealth(of.serviceId, of.envId) })
      setDropping(undefined)
    },
  })
  const facts = (i: PGHealth['unusedIndexes'][number]) => `${tableOf(i)} · ${bytes(i.bytes)}`
  return (
    <Over>
      <Closer title="Unused Indexes" onClose={onClose}>
        <Page>
          {indexes.length === 0 ? (
            <EmptyState title="Every index is used" />
          ) : (
            <Group>
              {indexes.map((i) => (
                <Row
                  key={`${i.schema}.${i.name}`}
                  title={
                    <span className="font-mono text-caption wrap-anywhere whitespace-normal">
                      {/* A long name breaks after an underscore. */}
                      {i.name.split(/(?<=_)/).map((part, n) => (
                        <Fragment key={n}>
                          {n > 0 && <wbr />}
                          {part}
                        </Fragment>
                      ))}
                    </span>
                  }
                  note={<span className="sm:hidden">{facts(i)}</span>}
                  value={<span className="max-sm:hidden">{facts(i)}</span>}
                  menuLabel={`${i.name}: more`}
                  menu={
                    <>
                      <MenuItem icon={<Table2 />} onSelect={() => place.go({ view: 'browse', open: `${i.schema}.${i.table}` }, true)}>
                        Open Table
                      </MenuItem>
                      <MenuItem icon={<Copy />} onSelect={() => void copyText(`${dropIndex(i)};`, 'Statement')}>
                        Copy as SQL
                      </MenuItem>
                    </>
                  }
                >
                  {canDrop && (
                    <Button size="sm" onClick={() => setDropping(i)}>
                      Drop…
                    </Button>
                  )}
                </Row>
              ))}
            </Group>
          )}
        </Page>
        <DropDialog
          index={dropping}
          problem={drop.error}
          loading={drop.isPending}
          onConfirm={(i) => drop.mutate(i)}
          onCancel={() => {
            setDropping(undefined)
            drop.reset()
          }}
        />
      </Closer>
    </Over>
  )
}

const tableOf = (i: { schema: string; table: string }) => (i.schema === 'public' ? i.table : `${i.schema}.${i.table}`)

function DropDialog({
  index,
  problem,
  loading,
  onConfirm,
  onCancel,
}: {
  index: PGHealth['unusedIndexes'][number] | undefined
  problem: unknown
  loading: boolean
  onConfirm: (i: PGHealth['unusedIndexes'][number]) => void
  onCancel: () => void
}) {
  // Kept while the dialog closes.
  const [last, setLast] = useState(index)
  if (index && index !== last) setLast(index)
  return (
    <ConfirmDialog
      open={!!index}
      onOpenChange={(o) => !o && onCancel()}
      title={`Drop ${last?.name}?`}
      description={last && `A query on ${tableOf(last)} that runs once in a while may still need it, and is slow without it.`}
      confirmLabel="Drop"
      danger
      loading={loading}
      onConfirm={() => last && onConfirm(last)}
    >
      {!!problem && <Refused error={problem} />}
    </ConfirmDialog>
  )
}
