import { Skeleton } from '@/components/ui/Skeleton'
import { cn } from '@/lib/cn'

// What is on its way, in the place it will take: the grid and the tree have no frame, and neither have these.

const WIDTHS = ['w-28', 'w-40', 'w-24', 'w-36', 'w-32', 'w-44']

/** The grid: the line of its names, and rows. */
export function LoadingRows({ rows = 10 }: { rows?: number }) {
  return (
    <div role="status" aria-label="Loading" className="animate-appear">
      <div className="h-10 border-b border-border" />
      {Array.from({ length: rows }, (_, i) => (
        <div key={i} className="flex h-9 items-center overflow-hidden border-b border-border pl-12 max-md:pl-5 [@media(hover:none)]:h-11">
          {['w-6', WIDTHS[i % 6], WIDTHS[(i + 4) % 6], WIDTHS[(i + 2) % 6]].map((w, c) => (
            <span key={c} className={cn('shrink-0', c === 0 ? 'w-14' : 'w-56')}>
              <Skeleton className={cn('h-2.5', w)} />
            </span>
          ))}
        </div>
      ))}
    </div>
  )
}

/** The lines of a document or a value. */
export function LoadingLines({ lines = 6 }: { lines?: number }) {
  return (
    <div role="status" aria-label="Loading" className="space-y-3 pt-1.5 animate-appear">
      {Array.from({ length: lines }, (_, i) => (
        <Skeleton key={i} className={cn('h-2.5 max-w-full', WIDTHS[i % 6])} />
      ))}
    </div>
  )
}
