import { ChevronsDownUp, ChevronsUpDown, Copy, CopyPlus, Ellipsis, Filter, Maximize2, Pencil, Trash2 } from 'lucide-react'
import { useEffect, useMemo, useRef, useState, type ReactNode, type Ref } from 'react'
import { Button } from '@/components/ui/Button'
import { IconButton } from '@/components/ui/IconButton'
import { MenuContent, MenuItem, MenuRoot, MenuSeparator, MenuTrigger } from '@/components/ui/Menu'
import { copyText } from '@/lib/clipboard'
import { bytes, pluralize } from '@/lib/format'
import type { MongoDocument } from '@/lib/types'
import { ColumnMenu } from './ColumnMenu'
import { naturalWidth } from './columns'
import { DataGrid } from './DataGrid'
import { spanOf, type GridHandle, type Spot } from './grid'
import { JsonTree } from './JsonTree'
import { LoadingLines } from './Loading'
import { condition, docId, documentTable, plainValue, readSort, tooLarge, withCondition, writeSort } from './mongoDocs'
import { shellLine } from './shell'

/** What a document's menu holds; in the tree it also opens and closes what is in it. */
type Items = (doc: MongoDocument, index: number, inTree?: ReactNode) => ReactNode

/** What can be done with a document. */
export function DocumentItems({ doc, children, onOpen, onEdit, onDuplicate, onDelete }: { doc: MongoDocument; children?: ReactNode; onOpen?: () => void; onEdit?: () => void; onDuplicate?: () => void; onDelete?: () => void }) {
  return (
    <>
      {onOpen && (
        <MenuItem icon={<Maximize2 />} onSelect={onOpen}>
          Open Document
        </MenuItem>
      )}
      {onEdit && (
        <MenuItem icon={<Pencil />} onSelect={onEdit}>
          Edit
        </MenuItem>
      )}
      {children}
      <MenuItem icon={<Copy />} onSelect={() => void copyText(plainValue(doc._id), 'ID')}>
        Copy ID
      </MenuItem>
      {tooLarge(doc) === undefined && (
        <MenuItem icon={<Copy />} onSelect={() => void copyText(JSON.stringify(doc, null, 2), 'Document')}>
          Copy as JSON
        </MenuItem>
      )}
      {onDuplicate && (
        <MenuItem icon={<CopyPlus />} onSelect={onDuplicate}>
          Duplicate
        </MenuItem>
      )}
      {onDelete && (
        <>
          <MenuSeparator />
          <MenuItem icon={<Trash2 />} danger onSelect={onDelete}>
            Delete…
          </MenuItem>
        </>
      )}
    </>
  )
}

/** An answer may hold a document twice, or one without an _id. */
function keysOf(docs: MongoDocument[]): string[] {
  const seen = new Set<string>()
  return docs.map((d, i) => {
    const id = docId(d) ?? ''
    if (seen.has(id)) return `${id} ${i}`
    seen.add(id)
    return id
  })
}

/** The documents one under the other, each open as far as it is short. */
export function DocumentTree({ docs, more = false, onMore, onOpen, items }: { docs: MongoDocument[]; more?: boolean; onMore?: () => void; onOpen: (index: number) => void; items: Items }) {
  const end = useRef<HTMLDivElement>(null)
  const ids = useMemo(() => keysOf(docs), [docs])
  useEffect(() => {
    const el = end.current
    if (!el || !more || !onMore) return
    const watch = new IntersectionObserver((seen) => seen[0].isIntersecting && onMore(), { root: el.parentElement, rootMargin: '800px' })
    watch.observe(el)
    return () => watch.disconnect()
  }, [more, onMore, docs.length])
  return (
    <div className="h-full overflow-y-auto overscroll-contain pb-(--foot)">
      <ul className="divide-y divide-border">
        {docs.map((d, i) => (
          <TreeDocument key={ids[i]} doc={d} onOpen={() => onOpen(i)} items={(inTree) => items(d, i, inTree)} />
        ))}
      </ul>
      <div ref={end}>
        {more && (
          <div className="px-12 pt-4 max-md:px-5">
            <LoadingLines lines={4} />
          </div>
        )}
      </div>
    </div>
  )
}

function TreeDocument({ doc, onOpen, items }: { doc: MongoDocument; onOpen: () => void; items: (inTree: ReactNode) => ReactNode }) {
  const [expand, setExpand] = useState<'auto' | 'all' | 'none'>('auto')
  const size = tooLarge(doc)
  return (
    <li className="group/doc relative py-3 pr-14 pl-12 max-md:pr-11 [contain-intrinsic-size:auto_240px] [content-visibility:auto] first:pt-1 max-md:pl-5">
      <JsonTree key={expand} expand={expand} value={size === undefined ? doc : { _id: doc._id }} />
      {size !== undefined && (
        <div className="mt-2 flex items-center gap-3 text-caption text-fg-muted">
          {bytes(size)}
          <Button size="sm" onClick={onOpen}>
            Open
          </Button>
        </div>
      )}
      <span className="absolute top-1.5 right-3.5 group-first/doc:-top-0.5 max-md:right-2">
        <MenuRoot>
          <MenuTrigger asChild>
            <IconButton size="sm" label="More" tooltip={false} className="text-fg-subtle">
              <Ellipsis className="size-[18px]" />
            </IconButton>
          </MenuTrigger>
          <MenuContent align="end">
            {items(
              size === undefined && (
                <MenuItem icon={expand === 'all' ? <ChevronsDownUp /> : <ChevronsUpDown />} onSelect={() => setExpand(expand === 'all' ? 'none' : 'all')}>
                  {expand === 'all' ? 'Collapse All' : 'Expand All'}
                </MenuItem>
              ),
            )}
          </MenuContent>
        </MenuRoot>
      </span>
    </li>
  )
}

/** The documents as rows: a column for every field they have. */
export function DocumentGrid({
  ref,
  name,
  widthsKey,
  docs,
  more = false,
  onMore,
  asked,
  onOpen,
  items,
}: {
  ref?: Ref<GridHandle>
  name: string
  widthsKey?: string
  docs: MongoDocument[]
  more?: boolean
  onMore?: () => void
  /** The expressions its headers read and write; the answer to a query has none. */
  asked?: { filter: string; sort: string; onFilter: (filter: string) => void; onSort: (sort: string) => void }
  onOpen: (index: number) => void
  items: Items
}) {
  const { columns, rows } = useMemo(() => documentTable(docs), [docs])
  // A field keeps the width it first had while more documents arrive.
  const [widths, setWidths] = useState<Record<string, number>>({})
  const fresh = columns.filter((c) => widths[c.name] === undefined)
  if (fresh.length > 0) {
    setWidths({ ...widths, ...Object.fromEntries(fresh.map((c) => [c.name, naturalWidth(c.name, c.type, rows.map((r) => r.cells[columns.indexOf(c)]?.slice(0, 400)))])) })
  }
  const order = asked && readSort(asked.sort)
  const copy = (spot: Spot) => {
    if (spot.to !== undefined) {
      const [from, to] = spanOf(spot)
      return void copyText(JSON.stringify(docs.slice(from, to + 1), null, 2), pluralize(to - from + 1, 'document'))
    }
    const v = docs[spot.row]?.[columns[spot.col].name]
    if (v !== undefined) void copyText(plainValue(v), 'Value')
  }
  return (
    <DataGrid
      ref={ref}
      label={name}
      columns={columns}
      natural={columns.map((c) => widths[c.name] ?? 120)}
      widthsKey={widthsKey}
      count={docs.length + (more ? 12 : 0)}
      rowAt={(i) => rows[i]}
      sort={order && { col: columns.findIndex((c) => c.name === order.column), desc: order.desc }}
      top={asked && `${asked.filter} ${asked.sort}`}
      onRange={(_, to) => {
        if (more && to >= docs.length) onMore?.()
      }}
      onOpen={(i) => docs[i] && onOpen(i)}
      opens="Open Document"
      onCopy={copy}
      head={
        asked &&
        ((col, close) => (
          <ColumnMenu
            name={columns[col].name}
            kind={columns[col].kind === 'json' ? 'other' : columns[col].kind}
            sort={order}
            onSort={(s) => {
              close()
              asked.onSort(writeSort(s))
            }}
            onFilter={(f) => {
              close()
              asked.onFilter(withCondition(asked.filter, f.c, condition(f, columns[col].type ?? 'string')))
            }}
          />
        ))
      }
      menu={(spot) => {
        const doc = docs[spot.row]
        const v = doc?.[columns[spot.col].name]
        if (spot.to !== undefined) {
          const [from, to] = spanOf(spot)
          return (
            <MenuItem icon={<Copy />} onSelect={() => copy(spot)}>
              Copy {pluralize(to - from + 1, 'Document')}
            </MenuItem>
          )
        }
        return (
          <>
            {v !== undefined && v !== null && (
              <MenuItem icon={<Copy />} onSelect={() => copy(spot)}>
                Copy Value
              </MenuItem>
            )}
            {asked && v !== undefined && (
              <MenuItem icon={<Filter />} onSelect={() => asked.onFilter(withCondition(asked.filter, columns[spot.col].name, shellLine(v)))}>
                Filter by This Value
              </MenuItem>
            )}
            <MenuSeparator />
            {doc && items(doc, spot.row)}
          </>
        )
      }}
    />
  )
}
