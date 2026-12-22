import { ArrowDown, ArrowUp, Maximize2 } from 'lucide-react'
import {
  memo,
  useCallback,
  useEffect,
  useId,
  useImperativeHandle,
  useLayoutEffect,
  useMemo,
  useRef,
  useState,
  type ClipboardEvent,
  type KeyboardEvent,
  type MouseEvent,
  type PointerEvent as ReactPointerEvent,
  type ReactNode,
  type Ref,
} from 'react'
import { flushSync } from 'react-dom'
import { MenuContent, MenuRoot, MenuTrigger } from '@/components/ui/Menu'
import { PopoverContent, PopoverRoot, PopoverTrigger } from '@/components/ui/Popover'
import { cn } from '@/lib/cn'
import { useMediaQuery } from '@/lib/mediaQuery'
import { describeBinary } from './binary'
import { CellEditor, type Finish } from './CellEditor'
import { fitWidths, shortType, type Kind } from './columns'
import { MOST_ROWS, offsets, spanOf, type GridColumn, type GridEditing, type GridHandle, type GridRow, type Spot } from './grid'
import { fromSheet } from './rowView'

const HEAD = 40
const GUTTER = 36
const NARROWEST = 56
const AHEAD = 14 // rows kept ready above and below what is seen

interface Editing {
  row: number
  col: number
  /** What was typed over the cell. */
  text?: string
  flip: boolean
}

/** Rows and columns with nothing around them: the one table of the Data place, for every engine. */
export function DataGrid({
  label,
  columns,
  natural,
  widthsKey,
  count,
  rowAt,
  sort,
  head,
  menu,
  edit,
  dim,
  empty,
  top,
  onRange,
  onOpen,
  opens = 'Open Row',
  onCopy,
  ref,
}: {
  label: string
  columns: GridColumn[]
  /** The width that shows each column whole. */
  natural: number[]
  /** Where widths the person set are kept in this browser. */
  widthsKey?: string
  count: number
  /** A row, or undefined while it is on its way. */
  rowAt: (index: number) => GridRow | undefined
  sort?: { col: number; desc: boolean }
  /** What a column's name opens. */
  head?: (col: number, close: () => void) => ReactNode
  /** What the right mouse button opens on a cell, or on the selected rows. */
  menu?: (spot: Spot) => ReactNode
  edit?: GridEditing
  /** The rows shown are the ones from before; the new ones are on their way. */
  dim?: boolean
  empty?: ReactNode
  /** What the rows were asked by: another order or filter starts at the top again. */
  top?: string
  onRange?: (from: number, to: number) => void
  onOpen?: (row: number) => void
  /** What that is called, where it is not the row itself. */
  opens?: string
  onCopy: (spot: Spot) => void
  ref?: Ref<GridHandle>
}) {
  const box = useRef<HTMLDivElement>(null)
  const ids = useId()
  const touch = useMediaQuery('(hover: none)')
  const phone = useMediaQuery('(max-width: 639px)')
  const rowHeight = touch ? 44 : 36
  const gutter = touch || !onOpen ? 8 : GUTTER
  const rows = Math.min(count, MOST_ROWS)

  const [size, setSize] = useState<{ width: number; height: number } | null>(null)
  const [seen, setSeen] = useState({ from: 0, to: 0 })
  const [aside, setAside] = useState(false)
  const [spot, setSpot] = useState<Spot | null>(null)
  const [editing, setEditing] = useState<Editing | null>(null)
  const [openHead, setOpenHead] = useState<number | null>(null)
  const [menuAt, setMenuAt] = useState<{ x: number; y: number; open: boolean }>()
  const [own, setOwn] = useWidths(widthsKey)
  const [asked, setAsked] = useState(top)
  if (asked !== top) {
    setAsked(top)
    setSpot(null)
    setEditing(null)
  }
  useLayoutEffect(() => {
    box.current?.scrollTo({ top: 0 })
  }, [top])

  const widths = useMemo(() => {
    const free = natural.map((w, i) => own[columns[i]?.name] ?? w)
    const fitted = fitWidths(free, (size?.width ?? 0) - gutter - 20)
    return natural.map((_, i) => own[columns[i]?.name] ?? (i === 0 && phone ? Math.min(fitted[i], 148) : fitted[i]))
  }, [natural, own, columns, size?.width, gutter, phone])
  const lefts = useMemo(() => offsets(widths, gutter), [widths, gutter])
  const total = gutter + widths.reduce((a, b) => a + b, 0)

  const measure = useCallback(() => {
    const el = box.current
    if (!el) return
    const from = Math.max(0, Math.floor(el.scrollTop / rowHeight) - AHEAD)
    const to = Math.min(rows, Math.ceil((el.scrollTop + el.clientHeight - HEAD) / rowHeight) + AHEAD)
    setSeen((s) => (s.from === from && s.to === to ? s : { from, to }))
    setAside(el.scrollLeft > 0)
    onRange?.(from, to)
  }, [rows, rowHeight, onRange])

  useLayoutEffect(() => {
    const el = box.current
    if (!el) return
    // Before the first paint, and again whenever the window changes its size.
    const watch = new ResizeObserver(() =>
      flushSync(() => {
        setSize((s) => (s?.width === el.clientWidth && s.height === el.clientHeight ? s : { width: el.clientWidth, height: el.clientHeight }))
        measure()
      }),
    )
    watch.observe(el)
    return () => watch.disconnect()
  }, [measure])

  const reveal = useCallback(
    (s: { row: number; col: number }) => {
      const el = box.current
      if (!el) return
      if (s.row >= 0) {
        const top = s.row * rowHeight
        const bottom = top + rowHeight + HEAD + 56
        if (top < el.scrollTop) el.scrollTop = top
        else if (bottom > el.scrollTop + el.clientHeight) el.scrollTop = bottom - el.clientHeight
      }
      if (s.col > 0) {
        const pinned = gutter + widths[0]
        const start = lefts[s.col] - pinned
        // Of a column wider than the window its beginning shows.
        const end = Math.min(start, lefts[s.col] + widths[s.col] + 20 - el.clientWidth)
        if (start < el.scrollLeft) el.scrollLeft = start
        else if (end > el.scrollLeft) el.scrollLeft = end
      } else el.scrollLeft = 0
    },
    [gutter, lefts, rowHeight, widths],
  )
  const go = useCallback(
    (s: Spot) => {
      setSpot(s)
      reveal({ row: s.to ?? s.row, col: s.col })
    },
    [reveal],
  )
  const begin = useCallback(
    (row: number, col: number, text?: string) => {
      // A value the server shortened is read whole first: changing half of it would lose the rest.
      const whole = !rowAt(row)?.cut?.has(col)
      const el = box.current
      if (!edit?.can(row, col) || !whole || !el) return onOpen?.(row)
      reveal({ row, col })
      // Near the end of the window an editor grows the other way.
      setEditing({ row, col, text, flip: col > 0 && lefts[col] + 480 > el.scrollLeft + el.clientWidth })
    },
    [edit, lefts, onOpen, reveal, rowAt],
  )

  useImperativeHandle(
    ref,
    () => ({
      select: (s, start) => {
        go(s)
        if (start) begin(s.row, s.col)
        else box.current?.focus({ preventScroll: true })
      },
      focus: () => box.current?.focus({ preventScroll: true }),
    }),
    [go, begin],
  )

  const finish = useCallback<Finish>(
    (value, then) => {
      if (!editing) return
      const { row, col } = editing
      setEditing(null)
      if (value !== undefined) edit?.set(row, col, value)
      if (then === 'next' || then === 'previous') {
        const by = then === 'next' ? 1 : -1
        for (let c = col + by; c >= 0 && c < columns.length; c += by) {
          if (!edit?.can(row, c)) continue
          go({ row, col: c })
          begin(row, c)
          return
        }
      }
      if (then !== 'left') box.current?.focus({ preventScroll: true })
    },
    [begin, columns.length, edit, editing, go],
  )

  function onKeyDown(e: KeyboardEvent<HTMLDivElement>) {
    if (editing || e.nativeEvent.isComposing) return
    // The menu of a name and the menu of a cell have keys of their own.
    if ((e.target as HTMLElement).closest('[data-radix-popper-content-wrapper]')) return
    const el = box.current
    if (!el) return
    const mod = e.metaKey || e.ctrlKey
    const at = spot ?? { row: Math.min(Math.round(el.scrollTop / rowHeight), rows - 1), col: 0 }
    const reach = at.to ?? at.row
    const screen = Math.max(1, Math.floor((el.clientHeight - HEAD - 56) / rowHeight) - 1)
    const down = (to: number) => {
      const row = Math.max(e.shiftKey ? 0 : -1, Math.min(rows - 1, to))
      go(e.shiftKey && at.row >= 0 ? { ...at, to: row } : { row, col: at.col })
    }
    const across = (to: number) => go({ row: at.row, col: Math.max(0, Math.min(columns.length - 1, to)) })
    const act = (): boolean => {
      switch (e.key) {
        case 'ArrowDown':
          down(!spot ? at.row : mod ? rows - 1 : reach + 1)
          return true
        case 'ArrowUp':
          down(!spot ? at.row : mod ? 0 : reach - 1)
          return true
        case 'ArrowRight':
          across(!spot ? 0 : mod ? columns.length - 1 : at.col + 1)
          return true
        case 'ArrowLeft':
          across(mod ? 0 : at.col - 1)
          return true
        case 'Home':
          if (mod) down(0)
          else across(0)
          return true
        case 'End':
          if (mod) down(rows - 1)
          else across(columns.length - 1)
          return true
        case 'PageDown':
          down(reach + screen)
          return true
        case 'PageUp':
          down(Math.max(0, reach - screen))
          return true
        case 'Escape':
          if (!spot) return false
          setSpot(spot.to === undefined ? null : { row: spot.row, col: spot.col })
          return true
      }
      if (mod && e.key.toLowerCase() === 'a' && rows > 0) {
        setSpot({ row: 0, col: at.col, to: rows - 1 })
        return true
      }
      if (!spot) return false
      if (spot.row < 0) {
        if (e.key !== 'Enter' && e.key !== ' ') return false
        setOpenHead(spot.col)
        return true
      }
      switch (e.key) {
        case 'Enter':
        case 'F2':
          begin(spot.row, spot.col)
          return true
        case ' ':
          onOpen?.(spot.row)
          return true
        case 'Backspace':
        case 'Delete':
          if (!edit) return false
          if (mod) edit.remove(spanOf(spot))
          else if (edit.can(spot.row, spot.col)) edit.set(spot.row, spot.col, edit.nullable(spot.col) ? null : '')
          return true
      }
      if (mod && e.key.toLowerCase() === 'c' && !window.getSelection()?.toString()) {
        onCopy(spot)
        return true
      }
      // Typing over a cell replaces what is in it, as in a sheet.
      if (!mod && [...e.key].length === 1 && edit?.can(spot.row, spot.col)) {
        begin(spot.row, spot.col, e.key)
        return true
      }
      return false
    }
    if (!act()) return
    e.preventDefault()
    e.stopPropagation()
    if (document.activeElement !== el && openHead === null) el.focus({ preventScroll: true })
  }

  const cellId = (row: number, col: number) => `${ids}-${row}-${col}`
  const cellOf = (e: MouseEvent): Spot | null => {
    const cell = (e.target as HTMLElement).closest<HTMLElement>('[data-col]')
    const row = cell?.closest<HTMLElement>('[data-row]')
    return cell && row ? { row: Number(row.dataset.row), col: Number(cell.dataset.col) } : null
  }
  function onClick(e: MouseEvent) {
    const s = cellOf(e)
    if (!s || editing) return
    if (touch) return onOpen?.(s.row)
    if (e.shiftKey && spot && spot.row >= 0) setSpot({ ...spot, to: s.row })
    else setSpot(s)
  }
  function onContextMenu(e: MouseEvent) {
    // Asked for with the keyboard it comes from the grid, and belongs to the cell one is on.
    const asked = e.target === box.current && spot && spot.row >= 0 ? spot : null
    const s = cellOf(e) ?? asked
    if (!s || !menu || editing || !rowAt(s.row)) return
    e.preventDefault()
    const at = asked && document.getElementById(cellId(asked.to ?? asked.row, asked.col))?.getBoundingClientRect()
    const [from, to] = spot?.to === undefined ? [-1, -1] : spanOf(spot)
    if (!asked && (s.row < from || s.row > to)) setSpot(s)
    setMenuAt({ x: at ? at.left + 12 : e.clientX, y: at ? at.bottom : e.clientY, open: true })
  }
  function onPaste(e: ClipboardEvent) {
    if (editing || !edit) return
    const at = spot && spot.row >= 0 ? { row: spanOf(spot)[0], col: spot.to === undefined ? spot.col : 0 } : null
    const text = e.clipboardData.getData('text/plain')
    const sheet = fromSheet(text, e.clipboardData.getData('text/html'))
    if (sheet) edit.paste(at, sheet)
    else if (at && edit.can(at.row, at.col)) edit.set(at.row, at.col, text)
    else return
    e.preventDefault()
  }

  const [from, to] = spot && spot.row >= 0 ? spanOf(spot) : [-1, -1]
  const shown = []
  for (let i = seen.from; i < Math.min(seen.to, rows); i++) shown.push(i)
  const closeHead = useCallback(() => setOpenHead(null), [])
  const focus = useCallback(() => box.current?.focus({ preventScroll: true }), [])

  return (
    <div
      ref={box}
      role="grid"
      aria-label={label}
      aria-rowcount={rows + 1}
      aria-colcount={columns.length}
      aria-readonly={!edit}
      aria-multiselectable
      aria-activedescendant={spot ? cellId(spot.row, spot.col) : undefined}
      tabIndex={0}
      data-aside={aside || undefined}
      onScroll={measure}
      onKeyDown={onKeyDown}
      onClick={onClick}
      onDoubleClick={(e) => {
        const s = cellOf(e)
        if (s && !editing && rowAt(s.row)) begin(s.row, s.col)
      }}
      onContextMenu={onContextMenu}
      onPaste={onPaste}
      onFocus={(e) => {
        if (e.target === e.currentTarget && !spot && rows > 0 && e.currentTarget.matches(':focus-visible')) setSpot({ row: Math.round(e.currentTarget.scrollTop / rowHeight), col: 0 })
      }}
      className="group/grid isolate h-full overflow-auto overscroll-contain outline-none select-none"
    >
      {size && (
        <>
          <div role="row" aria-rowindex={1} className="sticky top-0 z-20 flex min-w-full border-b border-border bg-bg" style={{ width: total, height: HEAD }}>
            {columns.map((c, i) => {
              const sorted = sort?.col === i
              const name = (
                <button
                  type="button"
                  tabIndex={-1}
                  title={c.type && `${c.name} ${c.type}`}
                  disabled={!head}
                  className={cn(
                    'flex h-7 max-w-full min-w-0 items-center gap-1.5 rounded-full px-2.5 text-caption transition-colors focus-visible:outline-none',
                    'enabled:hover:bg-surface-2 data-[state=open]:bg-surface-2',
                    spot?.row === -1 && spot.col === i && chosen,
                  )}
                >
                  <span className="truncate font-medium text-fg">{c.name}</span>
                  {c.type && <span className="shrink-[4] truncate text-micro text-fg-subtle">{shortType(c.type)}</span>}
                  {sorted && (sort.desc ? <ArrowDown className="size-3.5 shrink-0" aria-hidden /> : <ArrowUp className="size-3.5 shrink-0" aria-hidden />)}
                </button>
              )
              return (
                <div
                  key={c.name + i}
                  id={cellId(-1, i)}
                  role="columnheader"
                  aria-colindex={i + 1}
                  aria-sort={sorted ? (sort.desc ? 'descending' : 'ascending') : undefined}
                  className={cn('relative flex shrink-0 items-center px-0.5', c.end && 'justify-end', i === 0 && pinned)}
                  style={{ width: i === 0 ? gutter + widths[0] : widths[i], paddingLeft: i === 0 ? gutter + 2 : undefined }}
                >
                  {head ? (
                    <PopoverRoot open={openHead === i} onOpenChange={(o) => setOpenHead(o ? i : null)}>
                      <PopoverTrigger asChild>{name}</PopoverTrigger>
                      <PopoverContent align={c.end ? 'end' : 'start'} className="w-64">
                        <Head of={i} render={head} close={closeHead} />
                      </PopoverContent>
                    </PopoverRoot>
                  ) : (
                    name
                  )}
                  {!touch && <Handle width={widths[i]} onWidth={(w) => setOwn(c.name, w)} onReset={() => setOwn(c.name, Math.min(natural[i], 1200))} />}
                </div>
              )
            })}
          </div>
          {count === 0 ? (
            <div className="sticky left-0" style={{ width: size.width }}>
              {empty}
            </div>
          ) : (
            <div role="rowgroup" className={cn('relative min-w-full transition-opacity duration-surface', dim && 'opacity-40')} style={{ width: total, height: rows * rowHeight, lineHeight: `${rowHeight - 1}px` }}>
              {shown.map((i) => (
                <Line
                  key={i}
                  index={i}
                  row={rowAt(i)}
                  columns={columns}
                  widths={widths}
                  gutter={gutter}
                  height={rowHeight}
                  ids={ids}
                  active={spot?.row === i && spot.to === undefined ? spot.col : -1}
                  selected={spot?.to !== undefined && i >= from && i <= to}
                  onOpen={touch ? undefined : onOpen}
                  opens={opens}
                  editing={editing?.row === i ? editing : undefined}
                  edit={edit}
                  finish={finish}
                  focus={focus}
                />
              ))}
            </div>
          )}
          <div className="h-(--foot)" />
        </>
      )}
      {menu && (
        <MenuRoot open={!!menuAt?.open} onOpenChange={(open) => setMenuAt((m) => m && { ...m, open })}>
          <MenuTrigger asChild>
            <span aria-hidden className="pointer-events-none fixed size-0" style={{ left: menuAt?.x, top: menuAt?.y }} />
          </MenuTrigger>
          <MenuContent
            align="start"
            onCloseAutoFocus={(e) => {
              e.preventDefault()
              if (!box.current?.contains(document.activeElement)) box.current?.focus({ preventScroll: true })
            }}
          >
            {spot && spot.row >= 0 && menu(spot)}
          </MenuContent>
        </MenuRoot>
      )}
    </div>
  )
}

/** What a name opens, made only when it does. */
const Head = ({ of, render, close }: { of: number; render: (col: number, close: () => void) => ReactNode; close: () => void }) => render(of, close)

/** Stays at the left while the rest scrolls sideways, and then has an edge. */
const pinned = 'sticky left-0 z-[1] [background:inherit] group-data-aside/grid:after:absolute group-data-aside/grid:after:inset-y-0 group-data-aside/grid:after:right-0 group-data-aside/grid:after:w-px group-data-aside/grid:after:bg-border-strong'

/** The cell the keys act on; a finger opens the row instead. */
const chosen = 'shadow-[inset_0_0_0_1.5px_var(--fg)] [@media(hover:none)]:shadow-none'

const staged = '[background:linear-gradient(var(--change-soft),var(--change-soft)),var(--bg)]'

const Line = memo(function Line({
  index,
  row,
  columns,
  widths,
  gutter,
  height,
  ids,
  active,
  selected,
  onOpen,
  opens,
  editing,
  edit,
  finish,
  focus,
}: {
  index: number
  row: GridRow | undefined
  columns: GridColumn[]
  widths: number[]
  gutter: number
  height: number
  ids: string
  active: number
  selected: boolean
  onOpen?: (row: number) => void
  opens: string
  editing?: Editing
  edit?: GridEditing
  finish: Finish
  focus: () => void
}) {
  const whole = row?.state !== undefined
  return (
    <div
      role="row"
      aria-rowindex={index + 2}
      aria-selected={selected || undefined}
      data-row={index}
      className={cn(
        'group/row absolute left-0 flex w-full border-b border-border',
        whole ? staged : selected ? 'bg-surface-2' : active >= 0 ? 'bg-bg-subtle' : 'bg-bg hover:bg-bg-subtle',
        editing && 'z-10',
      )}
      style={{ top: index * height, height }}
    >
      {columns.map((c, i) => {
        const value = row?.cells[i]
        const changed = !whole && row?.changed?.has(i)
        return (
          <div
            key={i}
            id={`${ids}-${index}-${i}`}
            role="gridcell"
            aria-colindex={i + 1}
            aria-selected={active === i || undefined}
            data-col={i}
            className={cn(
              'shrink-0 px-3 font-mono text-caption',
              editing?.col === i ? 'relative' : 'overflow-hidden text-ellipsis whitespace-pre',
              c.end && 'text-right',
              i === 0 && pinned,
              (whole || changed) && 'text-change',
              row?.state === 'removed' && 'line-through',
              changed && staged,
              active === i && !editing && cn('rounded-xs', chosen),
            )}
            style={{ width: i === 0 ? gutter + widths[0] : widths[i], paddingLeft: i === 0 ? gutter + 12 : undefined }}
          >
            {i === 0 && row && onOpen && (
              <button
                type="button"
                tabIndex={-1}
                aria-label={opens}
                title={opens}
                onClick={(e) => {
                  e.stopPropagation()
                  onOpen(index)
                }}
                className={cn(
                  'absolute top-1/2 left-2 flex size-7 -translate-y-1/2 items-center justify-center rounded-full text-fg-subtle transition-opacity hover:bg-surface-3 hover:text-fg',
                  active >= 0 ? 'opacity-100' : 'opacity-0 group-hover/row:opacity-100',
                )}
              >
                <Maximize2 className="size-3.5" />
              </button>
            )}
            {editing?.col === i && edit ? (
              <CellEditor value={value ?? null} blank={value === null ? 'NULL' : value === undefined ? row?.blank?.[i] : undefined} text={editing.text} end={c.end} flip={editing.flip} choices={edit.choices(i)} nullable={edit.nullable(i)} finish={finish} onClosed={focus} />
            ) : row ? (
              <Value value={value} kind={c.kind} cut={row.cut?.has(i)} blank={row.blank?.[i]} />
            ) : (
              i < 8 && <span aria-hidden className="inline-block h-2 w-1/2 rounded-full bg-surface-2 align-middle animate-appear" />
            )}
          </div>
        )
      })}
    </div>
  )
})

/** More than this never fits a cell, and long texts by the hundred would slow the page. */
const LONGEST = 200

/** A value in one line, as the database writes it; what is no text says so in small slanted words. */
export function Value({ value, kind, cut, blank }: { value: string | null | undefined; kind?: Kind; cut?: boolean; blank?: string }) {
  if (value === undefined) return blank ? <Word>{blank}</Word> : null
  if (value === null) return <Word>NULL</Word>
  if (value === '') return <Word>empty</Word>
  const binary = kind === 'binary' ? describeBinary(value, cut) : null
  if (binary) return <Word>{binary.text}</Word>
  const line = value.length > LONGEST ? value.slice(0, LONGEST) : value
  return line.replace(/\s*\n\s*/g, ' ')
}

const Word = ({ children }: { children: ReactNode }) => <span className="inline-block font-sans text-micro text-fg-subtle italic">{children}</span>

/** The end of a column's name: dragged, it sets the width; pressed twice, everything in it shows. */
function Handle({ width, onWidth, onReset }: { width: number; onWidth: (w: number) => void; onReset: () => void }) {
  const from = useRef<{ x: number; width: number } | null>(null)
  const move = (e: ReactPointerEvent) => {
    if (from.current) onWidth(Math.max(NARROWEST, Math.min(1200, from.current.width + e.clientX - from.current.x)))
  }
  return (
    <span
      aria-hidden
      className="absolute inset-y-0 -right-1 z-10 flex w-2 cursor-col-resize touch-none justify-center opacity-0 transition-opacity hover:opacity-100 active:opacity-100"
      onPointerDown={(e) => {
        e.currentTarget.setPointerCapture(e.pointerId)
        from.current = { x: e.clientX, width }
      }}
      onPointerMove={move}
      onPointerUp={() => (from.current = null)}
      onPointerCancel={() => (from.current = null)}
      onDoubleClick={onReset}
    >
      <span className="my-2 w-0.5 rounded-full bg-border-strong" />
    </span>
  )
}

type Widths = Record<string, number>

/** The widths a person gave a table's columns, by name, kept in this browser. */
function useWidths(key: string | undefined): [Widths, (column: string, width: number) => void] {
  const [own, setOwn] = useState<Widths>(() => {
    try {
      return (key && (JSON.parse(localStorage.getItem(key) ?? '{}') as Widths)) || {}
    } catch {
      return {}
    }
  })
  useEffect(() => {
    if (key && Object.keys(own).length > 0) localStorage.setItem(key, JSON.stringify(own))
  }, [key, own])
  return [own, useCallback((column, width) => setOwn((w) => ({ ...w, [column]: Math.round(width) })), [])]
}
