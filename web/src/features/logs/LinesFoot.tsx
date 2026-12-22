import { ArrowDown } from 'lucide-react'
import { Dot } from '@/components/Pane'
import { cn } from '@/lib/cn'

const pill = 'inline-flex h-9 items-center gap-2 rounded-full bg-material text-caption font-medium shadow-float backdrop-blur-xl backdrop-saturate-150 animate-rise'

/** What floats at the foot of a log: what is wrong while it shows, and the way back to its newest line. */
export function LinesFoot({ note, away, onNewest }: { note?: string; /** Someone reads further up. */ away: boolean; onNewest: () => void }) {
  return (
    <div className="pointer-events-none absolute right-5 bottom-6 flex items-center gap-2 max-md:bottom-[calc(var(--foot)-8px)] sm:right-8">
      {note && (
        <span role="status" className={cn(pill, 'px-4 text-fg-muted')}>
          <Dot tone="warning" />
          {note}
        </span>
      )}
      {away && (
        <button type="button" onClick={onNewest} className={cn(pill, 'pointer-events-auto pr-4 pl-3 transition-[scale] active:scale-[0.98]')}>
          <ArrowDown aria-hidden className="size-4" />
          Newest
        </button>
      )}
    </div>
  )
}
