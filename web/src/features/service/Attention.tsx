import { TriangleAlert } from 'lucide-react'
import { cn } from '@/lib/cn'

/** The amber triangle and count a card shows; nothing when there is nothing. */
export function AttentionMark({ count, className }: { count: number; className?: string }) {
  if (count === 0) return null
  return (
    <span className={cn('inline-flex items-center gap-1 text-caption font-semibold text-warning tabular-nums', className)}>
      <TriangleAlert className="size-[15px]" aria-hidden />
      {count}
    </span>
  )
}
