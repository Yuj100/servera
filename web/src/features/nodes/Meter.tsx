import { cn } from '@/lib/cn'

/** A ratio against its limit: a neutral bar, red only past 90 % (and then the figure says so too). */
export function Meter({ pct, label, className }: { pct: number; label: string; className?: string }) {
  const v = Math.max(0, Math.min(100, pct))
  return (
    <div
      className={cn('h-1.5 overflow-hidden rounded-full bg-surface-3', className)}
      role="meter"
      aria-label={`${label} used`}
      aria-valuenow={Math.round(v)}
      aria-valuemin={0}
      aria-valuemax={100}
    >
      <div
        className={cn('h-full rounded-full transition-[width] duration-travel', v > 90 ? 'bg-danger' : 'bg-fg/80')}
        style={{ width: `${Math.max(v, 1.5)}%` }}
      />
    </div>
  )
}

/** A meter with its percentage on the left and what it is out of on the right. */
export function MeterCell({ pct, of, label, className }: { pct?: number; of: string; label: string; className?: string }) {
  return (
    <div className={cn('min-w-0', className)}>
      <div className="mb-1.5 flex items-baseline justify-between gap-2 text-caption">
        <span className={cn('font-medium tabular-nums', pct != null && pct > 90 && 'text-danger')}>{pct != null ? `${Math.round(pct)}%` : '—'}</span>
        <span className="truncate text-fg-subtle">{of}</span>
      </div>
      {pct != null ? <Meter pct={pct} label={label} /> : <div className="h-1.5 rounded-full bg-surface-3/60" />}
    </div>
  )
}
