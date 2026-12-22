import { ArrowUpRight, ChevronDown, ChevronUp, Download, Ellipsis, Undo2 } from 'lucide-react'
import { useEffect, useId, useLayoutEffect, useMemo, useRef, useState, type ReactNode } from 'react'
import { Closer } from '@/components/Closer'
import { Page } from '@/components/Page'
import { CopyButton } from '@/components/ui/CopyButton'
import { IconButton } from '@/components/ui/IconButton'
import { MenuContent, MenuRoot, MenuTrigger } from '@/components/ui/Menu'
import { SkeletonRows } from '@/components/ui/Skeleton'
import { cn } from '@/lib/cn'
import { bytesOf, describeBinary } from './binary'
import { Choices } from './CellEditor'
import { shortType, type Kind } from './columns'
import { Value } from './DataGrid'
import { compactJSON, parseJSON, prettyJSON, rewriteJSON } from './format'
import type { GridColumn, GridRow } from './grid'
import { isApply } from './held'
import { JsonTree } from './JsonTree'
import { useNarrow } from './place'
import { saveFile } from './saveFile'

export interface FieldEditing {
  can: (col: number) => boolean
  set: (col: number, value: string | null) => void
  /** Puts back what the database holds, or leaves a new row's value to it. */
  reset: (col: number) => void
  nullable: (col: number) => boolean
  choices: (col: number) => string[] | undefined
}

/** A row, read whole: every value in full, one under the other, and changed where it stands. */
export function RowPage({
  title,
  columns,
  row,
  whole,
  onStep,
  menu,
  edit,
  refersTo,
  onClose,
}: {
  title: ReactNode
  columns: GridColumn[]
  /** Undefined while it is on its way. */
  row: GridRow | undefined
  /** The full values of a row whose long ones were shortened: undefined until they are read. */
  whole?: { cells: ReadonlyArray<string | null> | undefined; failed: boolean }
  /** To the row before or after this one, where there is one. */
  onStep: { previous?: () => void; next?: () => void }
  menu?: ReactNode
  edit?: FieldEditing
  /** The row a value stands for in another table, and how to go there. */
  refersTo?: (col: number, value: string) => { label: string; open: () => void } | undefined
  onClose: () => void
}) {
  const reading = !row || (row.cut && row.cut.size > 0 && whole && !whole.cells && !whole.failed)
  return (
    <Closer
      title={title}
      onClose={onClose}
      aside={
        <>
          <IconButton label="Previous Row" disabled={!onStep.previous} onClick={onStep.previous}>
            <ChevronUp className="size-[18px]" />
          </IconButton>
          <IconButton label="Next Row" disabled={!onStep.next} onClick={onStep.next}>
            <ChevronDown className="size-[18px]" />
          </IconButton>
          {menu && (
            <MenuRoot>
              <MenuTrigger asChild>
                <IconButton label="More" tooltip={false}>
                  <Ellipsis className="size-[18px]" />
                </IconButton>
              </MenuTrigger>
              <MenuContent align="end">{menu}</MenuContent>
            </MenuRoot>
          )}
        </>
      }
    >
      <Page width="wide">
        <div className="mx-auto max-w-[880px]">
          {reading ? (
            <SkeletonRows rows={Math.min(columns.length, 12)} />
          ) : (
            <dl key={row.id} className="pane divide-y divide-border">
              {columns.map((c, i) => {
                const changed = row.changed?.has(i) || (row.state === 'new' && row.cells[i] !== undefined)
                const cut = !!row.cut?.has(i) && !whole?.cells
                const value = !changed && row.cut?.has(i) && whole?.cells ? whole.cells[i] : row.cells[i]
                return (
                  <Field
                    key={c.name + i}
                    column={c}
                    value={value}
                    blank={row.blank?.[i]}
                    cut={cut}
                    changed={!!changed}
                    gone={row.state === 'removed'}
                    edit={edit && row.state !== 'removed' && !cut && edit.can(i) ? edit : undefined}
                    index={i}
                    refers={value ? refersTo?.(i, value) : undefined}
                  />
                )
              })}
            </dl>
          )}
        </div>
      </Page>
    </Closer>
  )
}

function Field({
  column,
  index,
  value,
  blank,
  cut,
  changed,
  gone,
  edit,
  refers,
}: {
  column: GridColumn
  index: number
  value: string | null | undefined
  blank?: string
  cut: boolean
  changed: boolean
  gone: boolean
  edit?: FieldEditing
  refers?: { label: string; open: () => void }
}) {
  const [editing, setEditing] = useState(false)
  const name = useId()
  const read = useRef<HTMLDivElement>(null)
  const narrow = useNarrow()
  const binary = value && column.kind === 'binary' ? describeBinary(value, cut) : null
  const tree = useMemo(() => (value && !binary ? parseJSON(value) : undefined), [value, binary])
  // A column of text may hold JSON as well, and is then read and changed as that.
  const json = column.kind === 'json' || tree !== undefined
  const choices = edit?.choices(index)
  // Bytes are not typed by hand; they can only be taken away.
  const typed = edit && !binary
  const finish = (v: string | null | undefined) => {
    setEditing(false)
    if (v !== undefined) edit?.set(index, v)
  }
  const keep = (text: string | undefined, left: boolean) => {
    if (!left) setTimeout(() => read.current?.focus({ preventScroll: true }))
    if (text === undefined || (json && value && compactJSON(value) === compactJSON(text))) return finish(undefined)
    finish(text === '' && column.kind !== 'text' && edit?.nullable(index) ? null : rewriteJSON(value ?? '', text))
  }
  return (
    <div className="group/field flex min-h-[52px] gap-x-6 gap-y-1 px-5 py-2.5 max-md:flex-col">
      <dt id={name} className="flex w-60 max-w-full shrink-0 items-baseline gap-2 pt-1.5 max-md:w-full max-md:pt-0">
        <span className="truncate text-body font-medium">{column.name}</span>
        {column.type && (
          <span title={column.type} className="shrink-[4] truncate text-caption text-fg-subtle">
            {shortType(column.type)}
          </span>
        )}
      </dt>
      <dd className="relative flex min-w-0 flex-1 items-start gap-1">
        {editing && !choices ? (
          <FieldEditor label={column.name} value={value ?? ''} json={json} onDone={keep} />
        ) : (
          <div
            ref={read}
            role={typed && !json ? 'button' : 'group'}
            aria-describedby={name}
            tabIndex={0}
            onClick={(e) => {
              // Selecting a part of the text to copy it is not a wish to change it.
              if (typed && !window.getSelection()?.toString() && !(e.target as HTMLElement).closest('button')) setEditing(true)
            }}
            onKeyDown={(e) => {
              if (!typed || e.target !== e.currentTarget || (e.key !== 'Enter' && e.key !== ' ')) return
              e.preventDefault()
              setEditing(true)
            }}
            className={cn(
              'min-h-8 min-w-0 flex-1 rounded-xs py-1.5 outline-offset-2 font-mono text-caption leading-5 break-words whitespace-pre-wrap',
              typed && 'cursor-text',
              changed && 'text-change',
              gone && 'text-change line-through',
            )}
          >
            <Content value={value} kind={column.kind} binary={binary} tree={changed || gone ? undefined : tree} blank={blank} />
            {cut && <span className="text-fg-subtle"> …</span>}
            {editing && choices && <Choices value={value ?? null} choices={choices} nullable={!!edit?.nullable(index)} onDone={finish} onClosed={() => read.current?.focus()} />}
          </div>
        )}
        {(!editing || narrow) && (
          // While a value is being changed a press here leaves the keyboard where it is.
          <span className="flex shrink-0 items-center max-md:absolute max-md:-top-7 max-md:right-0" onMouseDown={(e) => editing && e.preventDefault()}>
            <span className="pointer-events-none flex items-center opacity-0 transition-opacity group-focus-within/field:pointer-events-auto group-focus-within/field:opacity-100 group-hover/field:pointer-events-auto group-hover/field:opacity-100">
              {edit && value !== null && !changed && edit.nullable(index) && (
                <button type="button" onClick={() => finish(null)} className="h-8 rounded-full px-2.5 text-micro font-medium text-fg-subtle transition-colors hover:bg-surface-2 hover:text-fg">
                  Set to NULL
                </button>
              )}
              {edit && changed && (
                <IconButton size="sm" label="Put Back" onClick={() => edit.reset(index)}>
                  <Undo2 className="size-3.5" />
                </IconButton>
              )}
              {binary && !cut && value && (
                <IconButton size="sm" label="Download" onClick={() => saveFile(bytesOf(value), `${column.name}.${binary.ending}`)}>
                  <Download className="size-3.5" />
                </IconButton>
              )}
              {value && !cut && <CopyButton value={value} label="Copy" />}
            </span>
            {refers && (
              <IconButton size="sm" label={refers.label} onClick={refers.open}>
                <ArrowUpRight className="size-4" />
              </IconButton>
            )}
          </span>
        )}
      </dd>
    </div>
  )
}

/** A value whole: JSON as a tree, a picture as one, other bytes in words. */
function Content({ value, kind, binary, tree, blank }: { value: string | null | undefined; kind: Kind; binary: ReturnType<typeof describeBinary>; tree: unknown; blank?: string }) {
  if (!value) return <Value value={value} kind={kind} blank={blank} />
  if (binary) return binary.image ? <Picture value={value} mime={binary.image} text={binary.text} /> : <Value value={value} kind="binary" />
  return tree === undefined ? value : <JsonTree value={tree} expand={value.length < 1500 ? 'all' : 'auto'} />
}

function Picture({ value, mime, text }: { value: string; mime: string; text: string }) {
  const [src, setSrc] = useState<string>()
  useEffect(() => {
    const url = URL.createObjectURL(new Blob([bytesOf(value)], { type: mime }))
    // A frame later, so the page is there before a large picture is read.
    const f = requestAnimationFrame(() => setSrc(url))
    return () => {
      cancelAnimationFrame(f)
      URL.revokeObjectURL(url)
    }
  }, [value, mime])
  return (
    <span className="flex flex-col items-start gap-2">
      {src && <img src={src} alt={text} className="max-h-80 max-w-full rounded-control" />}
      <Value value={text} />
    </span>
  )
}

/** A value being changed, in the place it is read. Leaving the field keeps what was typed. */
function FieldEditor({ label, value, json, onDone }: { label: string; value: string; json: boolean; /** With what was typed, or undefined to leave it as it was; `left` when the keyboard went elsewhere. */ onDone: (text: string | undefined, left: boolean) => void }) {
  const start = (json && prettyJSON(value)) || value
  const [draft, setDraft] = useState(start)
  const field = useRef<HTMLTextAreaElement>(null)
  const done = useRef(false)
  const lines = json || start.includes('\n')
  const end = (text: string | undefined, left = false) => {
    if (done.current) return
    done.current = true
    onDone(text === start ? undefined : text, left)
  }
  useLayoutEffect(() => {
    const el = field.current
    el?.focus()
    el?.setSelectionRange(el.value.length, el.value.length)
  }, [])
  useLayoutEffect(() => {
    const el = field.current
    if (!el) return
    el.style.height = '0'
    el.style.height = `${el.scrollHeight}px`
  }, [draft])
  return (
    <textarea
      ref={field}
      data-escape
      aria-label={label}
      rows={1}
      spellCheck={false}
      autoComplete="off"
      value={draft}
      onChange={(e) => setDraft(e.target.value)}
      onBlur={() => end(draft, true)}
      onKeyDown={(e) => {
        if (e.nativeEvent.isComposing) return
        if (isApply(e)) return end(draft)
        if (e.key === 'Escape') end(undefined)
        // Enter keeps the value; in a text of several lines it is a line, and with ⌘ it keeps.
        else if (e.key === 'Enter' && (e.metaKey || e.ctrlKey || (!lines && !e.shiftKey))) end(draft)
        else return
        e.preventDefault()
        e.stopPropagation()
      }}
      className="-mx-3 block max-h-[60vh] min-w-0 flex-1 resize-none overflow-y-auto rounded-xs bg-bg px-3 py-1.5 font-mono text-caption leading-5 shadow-[inset_0_0_0_1.5px_var(--change)] outline-none focus-visible:outline-none"
    />
  )
}
