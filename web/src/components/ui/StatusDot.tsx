import { cn } from '@/lib/cn'
import { toneBg, type StatusInfo } from '@/lib/status'

export function StatusDot({ info, className }: { info: StatusInfo; className?: string }) {
  return (
    <span className={cn('relative inline-flex size-2 shrink-0', className)} aria-hidden>
      {info.busy && <span className={cn('is-now absolute inset-0 rounded-full animate-pulse-dot', toneBg[info.tone])} />}
      <span className={cn('is-now relative inline-flex size-2 rounded-full', toneBg[info.tone])} />
    </span>
  )
}
