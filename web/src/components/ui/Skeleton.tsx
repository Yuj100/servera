import { cn } from '@/lib/cn'

/** One bar where a word or a picture will be. */
export function Skeleton({ className }: { className?: string }) {
  return <div aria-hidden className={cn('rounded-xs bg-surface-3 animate-shimmer', className)} />
}

const widths = ['w-40', 'w-56', 'w-32', 'w-48']

/**
 * A pane on its way: as many rows as it is likely to have. Nothing shows for the first moment, so a
 * quick answer does not flash (experience.md, "Waiting").
 */
export function SkeletonRows({ rows = 4, mark = false, className }: { rows?: number; mark?: boolean; className?: string }) {
  return (
    <div className={cn('pane divide-y divide-border animate-appear', className)} role="status" aria-label="Loading">
      {Array.from({ length: rows }, (_, i) => (
        <div key={i} className="flex h-[52px] items-center gap-4 px-5">
          {mark && <Skeleton className="size-5 shrink-0 rounded-full" />}
          <Skeleton className={cn('h-3 max-w-full', widths[i % widths.length])} />
        </div>
      ))}
    </div>
  )
}
