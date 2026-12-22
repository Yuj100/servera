import { cn } from '@/lib/cn'

/** One bar where a word or a picture will be. */
export function Skeleton({ className }: { className?: string }) {
  return <div aria-hidden className={cn('rounded-xs bg-surface-3 animate-shimmer', className)} />
}

const widths = ['w-40', 'w-56', 'w-32', 'w-48']

/**
 * A list on its way: the shape of its rows on their hairlines, a mark, a name and a line of detail.
 * Nothing shows for the first moment, so a quick answer does not flash (experience.md, "Waiting").
 */
export function SkeletonRows({ rows = 4, mark = false, className }: { rows?: number; mark?: boolean; className?: string }) {
  return (
    <div className={cn('flex flex-col divide-y divide-border animate-appear', className)} role="status" aria-label="Loading">
      {Array.from({ length: rows }, (_, i) => (
        <div key={i} className="flex h-14 items-center gap-3">
          {mark && <Skeleton className="size-6 shrink-0" />}
          <div className="flex min-w-0 flex-1 flex-col gap-2">
            <Skeleton className={cn('h-3 max-w-full', widths[i % widths.length])} />
            <Skeleton className="h-2.5 w-24" />
          </div>
          <Skeleton className="h-3 w-14 shrink-0" />
        </div>
      ))}
    </div>
  )
}
