import type { ReactNode } from 'react'
import { CopyButton } from '@/components/ui/CopyButton'
import { cn } from '@/lib/cn'

/** What something is, a line for each thing: its name, what it is, and what can be done with it. */
export function Facts({ children, className }: { children: ReactNode; className?: string }) {
  return <dl className={cn('divide-y divide-border', className)}>{children}</dl>
}

/** One line, or nothing when it is not known. `short` is for names of one word. */
export function Fact({ name, title, short, copy, end, children }: { name: string; title?: string; short?: boolean; /** What its copy button copies. */ copy?: string; end?: ReactNode; children: ReactNode }) {
  if (!children) return null
  return (
    <div className="flex min-h-11 items-center gap-3 py-1 max-sm:gap-2">
      <dt className={cn('shrink-0 text-body text-fg-muted', short ? 'w-20 max-sm:w-18' : 'w-32 max-sm:w-28')} title={title}>
        {name}
      </dt>
      <dd className="min-w-0 flex-1 text-body wrap-anywhere tabular-nums">{children}</dd>
      {(end || copy) && (
        <span className="-mr-1 flex shrink-0">
          {end}
          {copy && <CopyButton value={copy} label={`Copy ${name}`} />}
        </span>
      )}
    </div>
  )
}
