import { cn } from '@/lib/cn'
import { toneBg } from '@/lib/status'
import type { Trouble } from './node'

/** How full something is, as a line. Its figure stands beside it, so it says nothing itself. */
export function Meter({ value, tone, className }: { value: number | undefined; tone?: Trouble['tone']; className?: string }) {
  return (
    <span aria-hidden className={cn('block h-1 overflow-hidden rounded-full bg-surface-3', className)}>
      {value != null && (
        <span className={cn('block h-full rounded-full transition-[width] duration-panel', tone ? toneBg[tone] : 'bg-fg-muted')} style={{ width: `${Math.min(100, Math.max(value, 1.5))}%` }} />
      )}
    </span>
  )
}
