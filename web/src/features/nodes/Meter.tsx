import { cn } from '@/lib/cn'
import { HIGH } from './node'

/** How full something is, as a line. Its figure stands beside it, so it says nothing itself. */
export function Meter({ value, className }: { value: number | undefined; className?: string }) {
  return (
    <span aria-hidden className={cn('block h-1 overflow-hidden rounded-full bg-surface-3', className)}>
      {value != null && (
        <span
          className={cn('block h-full rounded-full transition-[width] duration-panel', value > HIGH ? 'bg-danger' : 'bg-fg-muted')}
          style={{ width: `${Math.min(100, Math.max(value, 1.5))}%` }}
        />
      )}
    </span>
  )
}
