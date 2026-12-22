import { ChevronDown } from 'lucide-react'
import { useState, type ReactNode } from 'react'
import { cn } from '@/lib/cn'

/**
 * A row that opens in place: what it is, and under it, once pressed, the rest of it. The chevron
 * turns; what comes appears under the row and pushes the others down.
 */
export function Disclosure({
  lead,
  title,
  value,
  children,
  startsOpen = false,
  inset = 'px-5',
}: {
  /** A small mark before it: how it stands. */
  lead?: ReactNode
  title: ReactNode
  /** Said at its end, in grey. */
  value?: ReactNode
  children: ReactNode
  startsOpen?: boolean
  /** The room at its sides: a pane's by default, none in a dialog. */
  inset?: string
}) {
  const [open, setOpen] = useState(startsOpen)
  return (
    <div>
      <button
        type="button"
        aria-expanded={open}
        onClick={() => setOpen(!open)}
        // 52 px like any row, with the hairline that is over all but the first.
        className={cn('group flex min-h-[51px] [:first-child>&]:min-h-[52px] w-full items-center gap-4 py-3 text-left text-body focus-visible:-outline-offset-2', inset, inset && 'transition-colors hover:bg-surface-2/70')}
      >
        {lead && <span className="flex w-4 shrink-0 justify-center">{lead}</span>}
        <span className="min-w-0 flex-1 font-medium text-pretty break-words">{title}</span>
        {value && <span className="shrink-0 text-fg-muted tabular-nums">{value}</span>}
        <ChevronDown aria-hidden className={cn('-mr-1 size-4 shrink-0 text-fg-subtle transition-[rotate,color] duration-surface group-hover:text-fg', open && 'rotate-180')} />
      </button>
      {open && <div className={cn('pb-4 animate-expand', inset, !!lead && 'pl-8')}>{children}</div>}
    </div>
  )
}
