import { ChevronRight } from 'lucide-react'
import { createContext, useContext, useState, type ReactNode } from 'react'
import { count } from '@/lib/format'
import { cn } from '@/lib/cn'
import { isObject, wrapperParts } from './shell'

const BARE_KEY = /^[A-Za-z_$][\w$]*$/

// How a tree opens: by depth and size, or every level open or closed (Expand All, Collapse All).
type Expand = 'auto' | 'all' | 'none'
const ExpandContext = createContext<Expand>('auto')

/**
 * A value as a tree: objects and arrays open and close, values are coloured by kind, and typed ones
 * stand in MongoDB's notation (ObjectId("…")). The first levels open; deeper or long ones start
 * closed and say what they hold. Change `expand` together with the tree's key: nodes read it when
 * they first render.
 */
export function JsonTree({ value, expand = 'auto' }: { value: unknown; expand?: Expand }) {
  const opens = holds(value) > 0
  return (
    <ExpandContext.Provider value={expand}>
      {/* The names stand in line with the text around them, the arrows beside it. */}
      <div className={cn('font-mono text-caption leading-[1.65]', opens && '-ml-[18px]')}>
        {opens ? <Entries value={value as Record<string, unknown> | unknown[]} depth={0} /> : <Leaf value={value} />}
      </div>
    </ExpandContext.Provider>
  )
}

/** How many values an object or a list holds; none where it is a value itself. */
function holds(value: unknown): number {
  if (Array.isArray(value)) return value.length
  return isObject(value) && !wrapperParts(value) ? Object.keys(value).length : 0
}

function Entries({ value, depth }: { value: Record<string, unknown> | unknown[]; depth: number }) {
  const entries: Array<[string, unknown]> = Array.isArray(value) ? value.map((v, i) => [String(i), v]) : Object.entries(value)
  return (
    <ul>
      {entries.map(([k, v]) => (
        <Node key={k} name={k} index={Array.isArray(value)} value={v} depth={depth} />
      ))}
    </ul>
  )
}

function KeyLabel({ name, index }: { name: string; index: boolean }) {
  if (index) return <span className="text-fg-subtle">{name}</span>
  return <span className="text-fg">{BARE_KEY.test(name) ? name : JSON.stringify(name)}</span>
}

/** A short list of plain values reads best on one line: [ "admin", "billing" ]. */
function shortList(value: unknown): value is unknown[] {
  return (
    Array.isArray(value) &&
    value.every((x) => x === null || typeof x !== 'object' || (isObject(x) && !!wrapperParts(x))) &&
    value.reduce((n: number, x) => n + (isObject(x) ? JSON.stringify(x).length : String(x).length + 2), 0) <= 64
  )
}

function Node({ name, index, value, depth }: { name: string; index: boolean; value: unknown; depth: number }) {
  const size = holds(value)
  const nested = size > 0 && !shortList(value)
  // Open the first two levels unless they are long; deeper ones open on demand.
  const expand = useContext(ExpandContext)
  const [open, setOpen] = useState(expand === 'all' || (expand === 'auto' && depth < 2 && size <= 25))
  if (!nested) {
    return (
      <li className="flex min-w-0 gap-1.5 pl-[18px]">
        <span className="shrink-0">
          <KeyLabel name={name} index={index} />
          <span className="text-fg-subtle">:</span>
        </span>
        <span className="min-w-0 break-words">
          <Leaf value={value} />
        </span>
      </li>
    )
  }
  const isArray = Array.isArray(value)
  const summary = isArray ? `${size} ${size === 1 ? 'item' : 'items'}` : `${size} ${size === 1 ? 'field' : 'fields'}`
  return (
    <li>
      <button
        type="button"
        onClick={() => setOpen(!open)}
        aria-expanded={open}
        aria-label={`${open ? 'Close' : 'Open'} ${name}`}
        className="group/key flex items-center gap-0.5 rounded text-left hover:bg-surface-3/60"
      >
        <ChevronRight className={cn('size-4 shrink-0 text-fg-subtle transition-transform', open && 'rotate-90')} aria-hidden />
        <KeyLabel name={name} index={index} />
        <span className="text-fg-subtle">:</span>
        <span className="ml-1.5 text-fg-subtle">{isArray ? '[' : '{'}</span>
        {!open && (
          <span className="ml-1 text-fg-subtle">
            … {isArray ? ']' : '}'} <span className="font-sans text-micro">{summary}</span>
          </span>
        )}
      </button>
      {open && (
        <>
          <div className="ml-[7px] border-l border-border pl-[9px]">
            <Entries value={value as Record<string, unknown> | unknown[]} depth={depth + 1} />
          </div>
          <span className="pl-[18px] text-fg-subtle">{isArray ? ']' : '}'}</span>
        </>
      )}
    </li>
  )
}

/** A value that does not open: coloured by kind. */
function Leaf({ value }: { value: unknown }): ReactNode {
  if (value === null || value === undefined) return <span className="text-[var(--syntax-literal)]">null</span>
  if (typeof value === 'boolean') return <span className="text-[var(--syntax-literal)]">{String(value)}</span>
  if (typeof value === 'number' || typeof value === 'bigint') return <span className="text-[var(--syntax-number)]">{String(value)}</span>
  if (typeof value === 'string') return value.length > LONG_TEXT ? <LongText value={value} /> : <span className="text-[var(--syntax-string)]">{JSON.stringify(value)}</span>
  if (isObject(value)) {
    const w = wrapperParts(value)
    // How many bits a number has shows where it is written, not where it is read.
    if (w && typeof value.$numberLong === 'string') return <span className="text-[var(--syntax-number)]">{value.$numberLong}</span>
    if (w) {
      return (
        <span>
          <span className="text-[var(--syntax-type)]">{w.name}</span>
          <span className="text-fg-subtle">(</span>
          <span className={w.argKind === 'string' ? 'text-[var(--syntax-string)]' : 'text-[var(--syntax-number)]'}>{w.arg}</span>
          <span className="text-fg-subtle">)</span>
        </span>
      )
    }
    if (Object.keys(value).length === 0) return <span className="text-fg-subtle">{'{}'}</span>
  }
  if (Array.isArray(value)) {
    if (value.length === 0) return <span className="text-fg-subtle">[]</span>
    return (
      <span>
        <span className="text-fg-subtle">[ </span>
        {value.map((x, i) => (
          <span key={i}>
            {i > 0 && <span className="text-fg-subtle">, </span>}
            <Leaf value={x} />
          </span>
        ))}
        <span className="text-fg-subtle"> ]</span>
      </span>
    )
  }
  return <span>{JSON.stringify(value)}</span>
}

const LONG_TEXT = 280

/** A long text shows its start, and all of it on request: one value should not fill the screen. */
function LongText({ value }: { value: string }) {
  const [all, setAll] = useState(false)
  return (
    <span>
      <span className="text-[var(--syntax-string)]">{all ? JSON.stringify(value) : `${JSON.stringify(value.slice(0, LONG_TEXT)).slice(0, -1)}…`}</span>{' '}
      <button type="button" onClick={() => setAll(!all)} className="font-sans text-micro text-fg-muted underline-offset-2 hover:text-fg hover:underline">
        {all ? 'Show Less' : `Show All ${count(value.length)} Characters`}
      </button>
    </span>
  )
}
