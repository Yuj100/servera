import { Eye, EyeOff } from 'lucide-react'
import type { ReactNode } from 'react'
import { cn } from '@/lib/cn'
import { CopyButton } from './ui/CopyButton'
import { IconButton } from './ui/IconButton'
import { Skeleton } from './ui/Skeleton'

/** What a client asks for to reach a database or a bucket, each to copy: what Connect opens. `wide` is for longer names. */
export function Facts({ wide, children }: { wide?: boolean; children: ReactNode }) {
  return <dl className={cn('divide-y divide-border', wide ? '[--fact:8.5rem] max-sm:[--fact:6.5rem]' : '[--fact:5rem] max-sm:[--fact:4.5rem]')}>{children}</dl>
}

/** One of them and its copy. `shown` is what stands there instead of it: a secret's dots, a name that breaks at its joints. */
export function Fact({ name, text, shown = text, children }: { name: string; text: string; shown?: ReactNode; children?: ReactNode }) {
  return (
    <FactLine
      name={name}
      end={
        <>
          {children}
          <CopyButton value={text} label={`Copy ${name}`} />
        </>
      }
    >
      <span className="font-mono text-caption wrap-anywhere text-fg">{shown}</span>
    </FactLine>
  )
}

export function FactLine({ name, end, children }: { name: string; end?: ReactNode; children: ReactNode }) {
  return (
    <div className="flex min-h-11 items-center gap-3 py-1 max-sm:gap-2">
      <dt className="w-(--fact) shrink-0 text-body text-fg-muted">{name}</dt>
      <dd className="min-w-0 flex-1 text-body text-fg-muted">{children}</dd>
      {end && <span className="-mr-1 flex shrink-0">{end}</span>}
    </div>
  )
}

/** Instead of a secret, until it is asked for. */
export const HIDDEN = '••••••••'

export function ShowButton({ shown, onChange }: { shown: boolean; onChange: (shown: boolean) => void }) {
  return (
    <IconButton size="sm" label={shown ? 'Hide' : 'Show'} aria-pressed={shown} onClick={() => onChange(!shown)}>
      {shown ? <EyeOff className="size-4" /> : <Eye className="size-4" />}
    </IconButton>
  )
}

export function FactsWaiting({ widths }: { widths: string[] }) {
  return (
    <div role="status" aria-label="Loading" className="divide-y divide-border animate-appear">
      {widths.map((w, i) => (
        <div key={i} className="flex h-11 items-center gap-3">
          <span className="w-20 shrink-0">
            <Skeleton className="h-3 w-12" />
          </span>
          <Skeleton className={`h-3 max-w-full ${w}`} />
        </div>
      ))}
    </div>
  )
}
