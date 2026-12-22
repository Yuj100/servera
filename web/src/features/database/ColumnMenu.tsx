import { ArrowDown, ArrowUp, Check, X } from 'lucide-react'
import { useId, useState, type ReactNode } from 'react'
import { Button } from '@/components/ui/Button'
import { Input, Select } from '@/components/ui/Input'
import { PopoverContent, PopoverRoot, PopoverTrigger } from '@/components/ui/Popover'
import { cn } from '@/lib/cn'
import type { DBFilter } from '@/lib/types'
import type { Kind } from './columns'
import { conditions, conditionWord, needsValue, type Op, type Sort } from './filters'

/** What a column's name opens: what it is, its order, and the rows to look for in it. */
export function ColumnMenu({
  facts,
  name,
  kind,
  choices,
  sort,
  onSort,
  onFilter,
}: {
  /** Its whole type, and what holds for it: "bigint · primary key". */
  facts?: ReactNode
  name: string
  kind: Kind
  choices?: string[]
  sort: Sort | undefined
  onSort: (s: Sort | undefined) => void
  onFilter: (f: DBFilter) => void
}) {
  return (
    <>
      {facts && <p className="px-4 pt-3 pb-1 text-caption break-words text-fg-subtle">{facts}</p>}
      <SortItems name={name} sort={sort} onSort={onSort} />
      <div className="mx-4 h-px bg-border" />
      <FilterForm column={name} kind={kind} choices={choices} onFilter={onFilter} />
    </>
  )
}

/** A column's two orders. The one in use, pressed again, gives the first order back. */
export function SortItems({ name, sort, onSort }: { name: string; sort: Sort | undefined; onSort: (s: Sort | undefined) => void }) {
  return (
    <div className="p-1.5">
      {[false, true].map((desc) => {
        const on = sort?.column === name && sort.desc === desc
        return (
          <button
            key={String(desc)}
            type="button"
            aria-pressed={on}
            onClick={() => onSort(on ? undefined : { column: name, desc })}
            className="flex h-9 w-full items-center gap-2.5 rounded-control px-2.5 text-left text-body transition-colors hover:bg-surface-3 focus-visible:bg-surface-3 focus-visible:outline-none"
          >
            {desc ? <ArrowDown className="size-4 text-fg-muted" aria-hidden /> : <ArrowUp className="size-4 text-fg-muted" aria-hidden />}
            <span className="flex-1">{desc ? 'Sort Descending' : 'Sort Ascending'}</span>
            {on && <Check className="size-4 text-fg-muted" aria-hidden />}
          </button>
        )
      })}
    </div>
  )
}

/** One condition: what to compare, and with what. */
function FilterForm({ column, kind, choices, start, onFilter }: { column: string; kind: Kind; choices?: string[]; start?: DBFilter; onFilter: (f: DBFilter) => void }) {
  const options = conditions(choices ? 'choice' : kind)
  const values = choices ?? (kind === 'boolean' ? ['true', 'false'] : undefined)
  const [op, setOp] = useState<Op>(start?.op ?? options[0])
  const [value, setValue] = useState(start?.v ?? values?.[0] ?? '')
  const id = useId()
  return (
    <form
      className="flex flex-col gap-2 p-3"
      onSubmit={(e) => {
        e.preventDefault()
        onFilter(needsValue(op) ? { c: column, op, v: value } : { c: column, op })
      }}
    >
      <Select aria-label="Condition" value={op} onChange={(e) => setOp(e.target.value as Op)}>
        {options.map((o) => (
          <option key={o} value={o}>
            {conditionWord(o, kind)}
          </option>
        ))}
      </Select>
      {needsValue(op) &&
        (values ? (
          <Select aria-label="Value" value={value} onChange={(e) => setValue(e.target.value)}>
            {values.map((v) => (
              <option key={v} value={v}>
                {v || 'empty'}
              </option>
            ))}
          </Select>
        ) : (
          <Input id={id} aria-label="Value" autoComplete="off" autoCapitalize="off" spellCheck={false} placeholder={kind === 'time' ? '2026-12-01' : undefined} value={value} onChange={(e) => setValue(e.target.value)} />
        ))}
      <Button type="submit">Filter</Button>
    </form>
  )
}

/** The conditions the rows were chosen by: each one can be changed, or taken away. */
export function Filters({
  filters,
  kindOf,
  choicesOf,
  onChange,
  className,
}: {
  filters: DBFilter[]
  kindOf: (column: string) => Kind
  choicesOf: (column: string) => string[] | undefined
  onChange: (filters: DBFilter[]) => void
  className?: string
}) {
  return (
    <div role="group" aria-label="Filters" className={cn('flex min-w-0 items-center gap-1.5 overflow-x-auto [scrollbar-width:none]', className)}>
      {filters.map((f, i) => (
        <Token
          key={`${f.c} ${f.op} ${f.v ?? ''}`}
          name={f.c}
          condition={conditionWord(f.op, kindOf(f.c))}
          value={needsValue(f.op) ? (f.v ?? '') : undefined}
          onRemove={() => onChange(filters.filter((_, n) => n !== i))}
          form={(close) => (
            <FilterForm
              column={f.c}
              kind={kindOf(f.c)}
              choices={choicesOf(f.c)}
              start={f}
              onFilter={(next) => {
                close()
                onChange(filters.map((x, n) => (n === i ? next : x)))
              }}
            />
          )}
        />
      ))}
    </div>
  )
}

/** One thing the rows were narrowed or ordered by, in words: "status is paid". */
export function Token({ what = 'filter', name, condition, value, onRemove, form }: { what?: 'filter' | 'order'; name: string; condition: string; value?: string; onRemove: () => void; form: (close: () => void) => ReactNode }) {
  const [open, setOpen] = useState(false)
  const text = [name, condition, value].filter((v) => v !== undefined).join(' ')
  return (
    <span className="flex h-9 shrink-0 items-center rounded-full bg-surface-2 pr-1 text-caption">
      <PopoverRoot open={open} onOpenChange={setOpen}>
        <PopoverTrigger asChild>
          <button type="button" aria-label={`Change ${what}: ${text}`} className="flex h-9 max-w-72 items-center gap-1.5 rounded-full pr-1 pl-3.5">
            <span className="shrink-0 font-medium">{name}</span>
            <span className="shrink-0 text-fg-muted">{condition}</span>
            {value !== undefined && <span className="truncate font-mono">{value === '' ? '""' : value}</span>}
          </button>
        </PopoverTrigger>
        <PopoverContent className="w-64">{form(() => setOpen(false))}</PopoverContent>
      </PopoverRoot>
      <button
        type="button"
        aria-label={`Remove ${what}: ${text}`}
        onClick={onRemove}
        className="flex size-7 shrink-0 items-center justify-center rounded-full text-fg-muted transition-colors hover:bg-surface-3 hover:text-fg"
      >
        <X className="size-3.5" />
      </button>
    </span>
  )
}
